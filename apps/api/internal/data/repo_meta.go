package data

import (
	"context"
	"fmt"
	"time"

	"api/internal/biz"
	"api/internal/data/ent"
	"api/internal/data/ent/repometa"
	"api/internal/data/ent/schema"
)

type repoMetaRepo struct {
	data *Data
}

// NewRepoMetaRepo wires the ent-backed implementation of
// biz.RepoMetaRepo. Declared as the biz interface so wire's Bind picks
// up the correct slot.
func NewRepoMetaRepo(d *Data) biz.RepoMetaRepo {
	return &repoMetaRepo{
		data: d,
	}
}

// Upsert writes a full snapshot for `repo`. Uses ent's unique-index
// collision detection: try Create, on constraint failure fall back to
// Update. Cheaper than a pre-check query for our write rate.
func (r *repoMetaRepo) Upsert(ctx context.Context, m *biz.RepoMeta) error {
	if m == nil || m.Repo == "" {
		return fmt.Errorf("repo_meta: Repo is required")
	}
	refreshedAt := unixToTime(m.RefreshedAt)
	platforms := m.Platforms
	if platforms == nil {
		platforms = []schema.PlatformInfo{}
	}

	artifactKind := m.ArtifactKind
	if artifactKind == "" {
		artifactKind = "image"
	}

	create := r.data.DB().RepoMeta.Create().
		SetRepo(m.Repo).
		SetLatestTag(m.LatestTag).
		SetTagCount(m.TagCount).
		SetSize(m.Size).
		SetCreated(m.Created).
		SetPlatforms(platforms).
		SetArtifactKind(artifactKind).
		SetArtifactType(m.ArtifactType).
		SetPullCount(m.PullCount).
		SetRefreshedAt(refreshedAt)
	if m.LastPulledAt != nil {
		create = create.SetLastPulledAt(unixToTime(*m.LastPulledAt))
	}
	if _, err := create.Save(ctx); err == nil {
		return nil
	} else if !ent.IsConstraintError(err) {
		return fmt.Errorf("repo_meta create: %w", err)
	}

	// Row exists → update. Pull counters are preserved (we don't reset
	// them on every meta refresh) so only fields driven by the manifest
	// fetch are touched here.
	update := r.data.DB().RepoMeta.Update().
		Where(repometa.RepoEQ(m.Repo)).
		SetLatestTag(m.LatestTag).
		SetTagCount(m.TagCount).
		SetSize(m.Size).
		SetCreated(m.Created).
		SetPlatforms(platforms).
		SetArtifactKind(artifactKind).
		SetArtifactType(m.ArtifactType).
		SetRefreshedAt(refreshedAt)
	if _, err := update.Save(ctx); err != nil {
		return fmt.Errorf("repo_meta update: %w", err)
	}
	return nil
}

func (r *repoMetaRepo) Get(ctx context.Context, repo string) (*biz.RepoMeta, error) {
	row, err := r.data.DB().RepoMeta.Query().
		Where(repometa.RepoEQ(repo)).
		Only(ctx)
	if err != nil {
		if ent.IsNotFound(err) {
			return nil, biz.ErrRepoMetaNotFound
		}
		return nil, err
	}
	return toBizRepoMeta(row), nil
}

func (r *repoMetaRepo) Delete(ctx context.Context, repo string) error {
	_, err := r.data.DB().RepoMeta.Delete().
		Where(repometa.RepoEQ(repo)).
		Exec(ctx)
	return err
}

func (r *repoMetaRepo) List(ctx context.Context) ([]*biz.RepoMeta, error) {
	rows, err := r.data.DB().RepoMeta.Query().
		Order(ent.Asc(repometa.FieldRepo)).
		All(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]*biz.RepoMeta, 0, len(rows))
	for _, row := range rows {
		out = append(out, toBizRepoMeta(row))
	}
	return out, nil
}

func (r *repoMetaRepo) AllRepos(ctx context.Context) ([]string, error) {
	return r.data.DB().RepoMeta.Query().
		Select(repometa.FieldRepo).
		Strings(ctx)
}

// ListStale returns repo names whose refreshed_at < before OR whose
// artifact_kind is still empty (legacy rows migrated from an older DB
// before artifact classification existed, backfilled once on first boot).
// Filter happens in SQL (refreshed_at and artifact_kind are indexed —
// see schema/repo_meta.go) so we don't load every row into memory.
func (r *repoMetaRepo) ListStale(ctx context.Context, before time.Time) ([]string, error) {
	return r.data.DB().RepoMeta.Query().
		Where(repometa.Or(
			repometa.RefreshedAtLT(before),
			repometa.ArtifactKindEQ(""),
		)).
		Select(repometa.FieldRepo).
		Strings(ctx)
}

// QueryPage is the DB-backed read path for the Overview endpoint. All
// filtering, sorting, and pagination happen at the SQL layer so memory
// stays bounded no matter how many repos the cache holds.
func (r *repoMetaRepo) QueryPage(ctx context.Context, f biz.OverviewFilter) (*biz.OverviewPage, error) {
	base := r.data.DB().RepoMeta.Query()
	if f.Query != "" {
		base = base.Where(repometa.RepoContainsFold(f.Query))
	}
	if len(f.ArtifactKinds) > 0 {
		kinds := f.ArtifactKinds
		for _, k := range kinds {
			if k == "image" {
				// Pre-backfill legacy rows have artifact_kind == "" and render as "image".
				kinds = append(append([]string(nil), kinds...), "")
				break
			}
		}
		base = base.Where(repometa.ArtifactKindIn(kinds...))
	}
	// Count is cheap over the indexed WHERE; do it before adding the
	// sort / limit so it reflects the filtered universe, not the page.
	total, err := base.Clone().Count(ctx)
	if err != nil {
		return nil, fmt.Errorf("repo_meta count: %w", err)
	}
	if total == 0 || f.Page > (total-1)/f.PageSize {
		return &biz.OverviewPage{Total: total}, nil
	}

	sortField := sortFieldFor(f.Sort)
	if f.Direction == biz.OverviewDesc {
		base = base.Order(ent.Desc(sortField))
	} else {
		base = base.Order(ent.Asc(sortField))
	}
	// Secondary sort by repo for stability — equal keys (e.g. two
	// repos with the same tag_count) keep the same relative order
	// across reruns, which matters for pagination UX.
	if sortField != repometa.FieldRepo {
		base = base.Order(ent.Asc(repometa.FieldRepo))
	}

	rows, err := base.
		Offset(f.Page * f.PageSize).
		Limit(f.PageSize).
		All(ctx)
	if err != nil {
		return nil, fmt.Errorf("repo_meta query: %w", err)
	}
	items := make([]*biz.RepoMeta, 0, len(rows))
	for _, row := range rows {
		items = append(items, toBizRepoMeta(row))
	}
	return &biz.OverviewPage{Items: items, Total: total}, nil
}

// sortFieldFor maps the biz sort enum to the ent field name. Keep the
// default-to-name behaviour for unknown values so a typo in the DTO
// can't crash the query.
func sortFieldFor(s biz.OverviewSort) string {
	switch s {
	case biz.OverviewSortSize:
		return repometa.FieldSize
	case biz.OverviewSortUpdated:
		return repometa.FieldCreated
	case biz.OverviewSortTagCount:
		return repometa.FieldTagCount
	default:
		return repometa.FieldRepo
	}
}

// IncrementPull atomically bumps pull_count and sets last_pulled_at.
// Uses ent's AddPullCount so concurrent pulls don't clobber each other.
// Returns the number of rows affected — 0 means the repo isn't in the
// cache yet, letting the caller trigger a refresh.
func (r *repoMetaRepo) IncrementPull(ctx context.Context, repo string, at time.Time) (int, error) {
	n, err := r.data.DB().RepoMeta.Update().
		Where(repometa.RepoEQ(repo)).
		AddPullCount(1).
		SetLastPulledAt(at).
		Save(ctx)
	if err != nil {
		if ent.IsNotFound(err) {
			return 0, nil
		}
		return 0, err
	}
	return n, nil
}

// --- conversions ---

func toBizRepoMeta(row *ent.RepoMeta) *biz.RepoMeta {
	kind := row.ArtifactKind
	if kind == "" {
		kind = "image"
	}
	m := &biz.RepoMeta{
		Repo:         row.Repo,
		LatestTag:    row.LatestTag,
		TagCount:     row.TagCount,
		Size:         row.Size,
		Created:      row.Created,
		Platforms:    row.Platforms,
		ArtifactKind: kind,
		ArtifactType: row.ArtifactType,
		PullCount:    row.PullCount,
		RefreshedAt:  row.RefreshedAt.Unix(),
	}
	if row.LastPulledAt != nil {
		ts := row.LastPulledAt.Unix()
		m.LastPulledAt = &ts
	}
	return m
}

// unixToTime converts a unix-second value to time.Time, falling back to
// time.Now() when the input is zero (callers that want "now" often just
// set RefreshedAt to 0 and let the layer stamp it).
func unixToTime(sec int64) time.Time {
	if sec == 0 {
		return time.Now()
	}
	return time.Unix(sec, 0)
}

var _ biz.RepoMetaRepo = (*repoMetaRepo)(nil)

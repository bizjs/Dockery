package conf

// Dockery maps the dockery section of the config file.
type Dockery struct {
	Keystore   DockeryKeystore   `yaml:"keystore"`
	Token      DockeryToken      `yaml:"token"`
	Admin      DockeryAdmin      `yaml:"admin"`
	Session    DockerySession    `yaml:"session"`
	GC         DockeryGC         `yaml:"gc"`
	Webhook    DockeryWebhook    `yaml:"webhook"`
	Registry   DockeryRegistry   `yaml:"registry"`
	Reconciler DockeryReconciler `yaml:"reconciler"`
}

type DockeryKeystore struct {
	PrivatePath string `yaml:"private_path"`
	JWKSPath    string `yaml:"jwks_path"`
}

type DockeryToken struct {
	// Issuer and audience must match Distribution's issuer and service.
	Issuer     string `yaml:"issuer"`
	Audience   string `yaml:"audience"`
	TTLSeconds int    `yaml:"ttl_seconds"`
	PublicURL  string `yaml:"public_url"`
}

type DockeryAdmin struct {
	Username string `yaml:"username"`
	Password string `yaml:"password"`
}

type DockerySession struct {
	TTLHours     int    `yaml:"ttl_hours"`
	CookieName   string `yaml:"cookie_name"`
	CookieSecure bool   `yaml:"cookie_secure"`
}

type DockeryGC struct {
	SupervisorctlBin string `yaml:"supervisorctl_bin"`
	SupervisordConf  string `yaml:"supervisord_conf"`
	RegistryBin      string `yaml:"registry_bin"`
	RegistryConf     string `yaml:"registry_conf"`
	ServiceName      string `yaml:"service_name"`
	RegistryRootDir  string `yaml:"registry_root_dir"`
	TimeoutSeconds   int    `yaml:"timeout_seconds"`

	// Nil preserves the default. An explicit false disables the option.
	DeleteUntagged  *bool `yaml:"delete_untagged"`
	PruneEmptyRepos *bool `yaml:"prune_empty_repos"`
}

type DockeryWebhook struct {
	SecretPath string `yaml:"secret_path"`
}

type DockeryRegistry struct {
	UpstreamURL string `yaml:"upstream_url"`
}

type DockeryReconciler struct {
	IntervalMinutes int `yaml:"interval_minutes"`
}

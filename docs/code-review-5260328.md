# Dockery 代码审查 · 5260328

按工作区的 [AGENTS.md](../AGENTS.md) 审查。未发现有充分证据列为 P0 的问题。建议优先处理删除操作和开发凭据输出，再处理审计分页、目录同步及性能问题。优先级表示修复顺序。

## P1 · 优先修复

### 1. 确认删除后，实际删除的内容可能已经变化

[前端删除服务](../apps/web-ui/src/services/registry.service.ts#L161)只发送标签名，并将响应声明为 `null`。[API](../apps/api/internal/service/registry.go#L938)在收到请求时才解析标签，按当时的摘要删除并返回实际摘要。[页面](../apps/web-ui/src/pages/TagList/view-model.ts#L178)却用列表加载时的旧摘要移除关联行。批量删除也用旧摘要跳过后续请求。

**静态确认，未执行真实并发删除。** 对允许覆盖的标签，若用户打开确认框时标签指向 A，确认前又推送了 B，服务端会删除 B，页面可能同时隐藏仍指向 A 的其他标签。仅修正响应类型无法防止误删。

建议确认时携带预期摘要。服务端校验不一致时返回冲突，要求刷新后重新确认，校验通过后只删除已确认的摘要。前端使用实际返回值更新列表，对摘要缺失或变化的条目重新加载。回归测试应覆盖确认前改指向和共享摘要两种情况。

### 2. 开发环境会把管理员密码写入终端

[Makefile 第 20 行](../Makefile#L20)在启动时直接输出管理员密码，包括调用者覆盖的值。若保留终端日志或分享启动输出，凭据会一并保留。复用已有数据卷时，启动参数也可能与实际密码不同。

建议只显示访问地址和账号，说明密码仅用于首次初始化。用虚拟值检查启动输出不包含该值。此项通过源码确认，未读取实际密码。

### 3. 单条删除重试成功后，列表仍被错误提示遮住

**临时 Vitest 已复现。** 加载两个不同摘要的标签，让首次删除失败、第二次成功。列表中仍有一条记录，但 [ViewModel](../apps/web-ui/src/pages/TagList/view-model.ts#L188) 保留了 `tags.error.remove`。[表格渲染条件](../apps/web-ui/src/pages/TagList/index.tsx#L174)要求没有任何错误，因此用户看到成功提示后仍看不到剩余标签。

建议把删除错误放在对话框内，只有加载失败才隐藏表格。覆盖失败后取消、失败后重试成功两条路径。

### 4. 批量删除把已移除的标签留在重试列表

**临时 Vitest 已复现。** 选中共享摘要的 `latest` 和 `v1`，第一次请求失败，第二次成功。[批量删除逻辑](../apps/web-ui/src/pages/TagList/view-model.ts#L266)按成功摘要移除两行，却把早先失败的 `latest` 留在选中项和失败列表中。实际观察到列表为空，选中项仍为 `['latest']`。

建议根据最终仍存在的标签生成重试集合，区分请求失败次数和未删除标签数。响应不确定时先重新读取标签。将该场景加入[现有共享摘要测试](../apps/web-ui/src/pages/TagList/view-model.test.ts#L56)。

## P2 · 一致性、性能和维护

| 问题及证据 | 建议与验证 |
| --- | --- |
| **审计日志旧响应覆盖新响应，临时 Vitest 已复现。** [每页条数选择器](../apps/web-ui/src/pages/Admin/Audit/index.tsx#L186)在加载中仍可操作。[reload](../apps/web-ui/src/pages/Admin/Audit/view-model.ts#L115)无条件提交结果。模拟新响应先返回、旧响应后返回，总数从 100 回退到 50。 | 参照 Catalog 使用请求序号，同时拦截过期成功和失败响应。用两个可控 Promise 验证乱序返回后列表、总数与页大小一致。 |
| **目录同步可能把不完整的结果当成完整快照，静态风险。** [游标解析](../apps/api/internal/util/registryfetch/client.go#L238)对无法解析的下一页链接返回空串。[对账逻辑](../apps/api/internal/biz/reconciler.go#L193)将其视为结束，并[删除未出现的缓存行](../apps/api/internal/biz/reconciler.go#L158)。影响目录缓存，不会删除上游镜像。 | 区分正常末页与损坏的下一页信息。出现解析错误或重复游标时中止本轮删除。用两页夹具验证异常时第二页缓存和拉取统计仍保留。 |
| **受限用户查询加载全量仓库，静态成本。** [受限路径](../apps/api/internal/service/registry.go#L229)先[读取全部元数据](../apps/api/internal/data/repo_meta.go#L104)，再匹配权限、筛选、排序和分页。用户只能看到少量仓库时仍需读取全表。 | 先用大目录基准测试记录内存和延迟。可将搜索和制品类型条件下推到 SQL，分批匹配权限。保持权限过滤在计数和分页之前。 |
| **标签详情的并发限额只限制活跃任务。** [TagDetails](../apps/api/internal/service/registry.go#L657)先为每个标签创建 goroutine，再等待信号量。等待任务数随标签总数增长。 | 改为固定工作池或在启动任务前获取名额，取消请求时停止派发。比较大量标签下的峰值 goroutine 数与取消耗时。 |
| **重复分页与未使用的封装。** [标签页面](../apps/web-ui/src/pages/TagList/index.tsx#L59)和 [ViewModel](../apps/web-ui/src/pages/TagList/view-model.ts#L314)都计算分页。仓库内未找到 `pagedTagList` 和 [listImageTags](../apps/web-ui/src/services/registry.service.ts#L155) 的调用方。 | 将分页计算提取为供快照和 ViewModel 共用的纯函数。确认无外部调用后移除闲置封装。 |

## 验证记录与边界

- 前端使用 pnpm 12.5.1。lint、Vitest 和生产构建通过，原有 6 个测试文件共 27 项通过。英语、简体中文、俄语的键、占位符和复数形式检查通过，未逐句评估翻译质量。
- API 的 `go build ./...`、`go vet ./...`、`make test` 和根目录 `make test-integration` 均通过。检查了公开、会话、管理员路由分组，现有权限、Docker Token、TagGuard 和缓存回归测试通过。
- `make test-e2e` 通过，包含 10 个 Chromium 用例，以及 Docker CLI、代理路由、重启持久化和部署覆盖配置测试。
- 另外编写了三个临时 ViewModel 测试，分别触发上述三个断言失败。临时文件已清理，尚未将它们加入正式测试套件。
- 范围为仓库级检查和重点路径源码审阅，假设使用项目自带 Caddy、Distribution 和本地存储。未逐行审查生成代码，未验证生产配置、外部对象存储、TLS 终止、第三方依赖安全或实际大规模负载。权限检查以现有防护和回归测试为限，未开展独立渗透测试。

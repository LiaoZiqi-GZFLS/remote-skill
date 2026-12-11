# rsk 发布与升级规范

## 1. 版本规则

`rsk` 使用语义化版本：`MAJOR.MINOR.PATCH`，Git tag 必须带 `v` 前缀。

| 变更 | 版本动作 | 示例 |
|---|---|---|
| 修复兼容性问题、文档、小性能改进 | 增加 PATCH | `0.3.0 -> 0.3.1` |
| 新增向后兼容的命令、参数、协议方法 | 增加 MINOR | `0.3.1 -> 0.4.0` |
| 删除命令、改变默认语义或需要用户迁移 | 增加 MAJOR | `0.4.0 -> 1.0.0` |
| 预发布验证 | 使用 prerelease tag | `0.5.0-rc.1` |

`internal/version/version.go` 中的 `Version` 必须与 tag 完全对应，例如 tag
`v0.4.0` 对应 `Version = "0.4.0"`。发布工作流会拒绝不一致的 tag。

如果线协议发生不兼容变化，必须同时增加 `internal/proto.APIVersion`。仅增加
方法或可选 JSON 字段属于兼容变化，不必修改 API 版本。

## 2. 发布前检查

每次正式发布必须完成：

```bash
go test ./...
go vet ./...
./build.sh          # Windows 使用 pwsh build.ps1 -All
```

发布必须包含以下客户端资产，名称不得改变：

```text
rsk_linux_amd64
rsk_linux_arm64
rsk_darwin_amd64
rsk_darwin_arm64
rsk_windows_amd64.exe
rsk_windows_arm64.exe
SHA256SUMS.txt
SHA256SUMS.txt.sig
```

客户端内嵌的远端 `rskilld` 平台由 `tools/pack` 生成。`SHA256SUMS.txt` 必须覆盖
每个 `rsk_*` 客户端，并用发布私钥生成 `SHA256SUMS.txt.sig`。升级器先验证
Ed25519 签名，再校验客户端 SHA-256；缺失或验证失败都会拒绝升级。

还需验证：

- `rsk version` 与 tag 一致。
- `rsk doctor <host>` 可引导新版本远端守护进程。
- 旧版本守护进程升级后，已有 keeper 会话仍可继续。
- `rsk upgrade --dry-run` 能选中当前平台资产。
- 从上一个正式版本执行 `rsk upgrade` 后，`rsk version` 显示新版本。
- 若本版本修改了会话生命周期或协议，至少运行一次真实 SSH E2E。

## 3. 发布流程

1. 更新版本号和面向用户的变更说明。
2. 在干净工作区完成测试、静态检查和全平台构建。
3. 提交并推送 `main`。
4. 创建并推送 tag，例如 `git tag -a v0.4.0 -m "rsk v0.4.0"`。
5. 推送 tag：`git push origin v0.4.0`。
6. GitHub Actions 的 `release.yml` 会再次测试、构建资产、生成校验和并创建
   GitHub Release。
7. 确认 `/releases/latest` 已指向新版本，并检查 Release 资产是否齐全。

打 tag 前可手动运行 `release-preflight.yml`，确认仓库 Secret 能签出与内嵌公钥
匹配的签名。若存在 `docs/release-notes-<tag>.md`，发布工作流会使用它作为
Release Notes，否则使用 GitHub 自动生成的提交列表。

发布仓库必须配置 `RSK_RELEASE_SIGNING_KEY` secret。它是 base64 编码的 32 字节
Ed25519 private seed，只能保存在密码管理器和 GitHub secret 中，不得提交。公开的
32 字节 public key 内嵌在客户端。可使用以下命令生成：

```bash
go run ./tools/releasesign keygen \
  -private /secure/path/rsk-release-signing-key.b64 \
  -public ./rsk-release-signing-key.pub
```

配置 GitHub secret：

```bash
gh secret set RSK_RELEASE_SIGNING_KEY < /secure/path/rsk-release-signing-key.b64
```

轮换签名密钥意味着发布新的客户端构建；旧客户端无法验证新密钥签出的后续版本。

Tag 一经发布不得移动或重用。需要修复已发布版本时，发布新的 PATCH 版本，不要
覆盖原 tag 或同名资产。

## 4. 自动更新检查

- 正常 `rsk` 命令最多每 24 小时检查一次 GitHub 最新稳定 Release。
- 检查由隐藏的 `rsk __update-check` 子进程完成，不阻塞前台命令。
- 检查结果写入 `~/.rsk/update.json`，通知最多每 24 小时显示一次。
- 并发命令通过本地锁确保同一时间只有一个检查子进程。
- 网络失败使用指数退避，最多等待 6 小时再试，不会占满 24 小时窗口。
- 提示只写入 `stderr`，不得进入 `stdout`、`--json` 数据或退出码。
- `RSK_NO_UPDATE_CHECK=1` 必须完全关闭自动检查。
- `rsk version --check` 是显式的前台检查，不依赖缓存。
- 网络错误、GitHub 限流和离线环境必须静默降级，不得影响原命令。

发布稳定版本时，GitHub 的 “latest stable release” 必须指向它。预发布版本需要
标记为 prerelease，不得用于默认升级提示。

## 5. 显式升级

自动检查只负责提示，永远不得静默下载或替换二进制。用户必须执行：

```bash
rsk upgrade --dry-run
rsk upgrade
```

升级器必须遵守：

1. 只从 `LiaoZiqi-GZFLS/remote-skill` 的 GitHub Release 下载。
2. 只对更新的语义版本执行升级；`--force` 才允许重装同版本。
3. 选择与 `GOOS/GOARCH` 精确匹配的资产。
4. 验证 `SHA256SUMS.txt.sig`，再校验客户端 SHA-256。
5. 执行新二进制的 `version`，确认版本号与 Release tag 一致。
6. 在原文件所在文件系统创建临时文件，校验完成后原子替换。
7. 保留上一版本备份 `rsk.old` 或 `rsk.exe.old`。
8. Windows 上由隐藏 helper 等当前进程退出后完成替换；失败时恢复备份。

禁止功能：

- 降级到较旧正式版或 prerelease。
- 自动重启所有远端 daemon 作为升级的一部分。
- 把 GitHub token、代理凭据或主机信息写入更新缓存。
- 将升级结果混入命令的 JSON 标准输出。

## 6. 兼容性承诺

- 新客户端首次连接旧守护进程时应自动升级远端二进制。
- 远端 daemon 升级不得主动终止 keeper 会话。
- 默认空闲回收只休眠会话并保留快照；显式 `prune`/`down --session` 才忘记状态。
- 旧客户端遇到不兼容协议必须明确报错，并提示重新安装或升级。
- 更新缓存格式必须向后兼容；读取未知字段应忽略，缺失字段应使用安全默认值。
- 官方构建必须注入 `Commit` 和 UTC `BuildTime`，并在 `rsk version` 中可查。

## 7. Release Notes

Release Notes 至少包含：

- 新增功能。
- 行为变化和默认值变化。
- 已知限制。
- 升级注意事项。
- 不兼容变化（如有）。

破坏性变化必须在标题或首段明确写出，不能只藏在提交列表里。

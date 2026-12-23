# 完整源码与个人版恢复

当前源码为 **VoHive Plus 0.1.46-personal-classic（2026-12-23）**。本轮生产从043选择性适配 PCSC MF 无FCP修复；公开应用源码由025补齐至当前版本。具体行为、验证与限制见 [发布说明](releases/0.1.46/README.md)。历史恢复附件、规则和其他既有资料沿用原内容；不包含新的私有配置或运行数据。

source/vohive-plus 包含完整 Go/Vue/第三方源码、锁文件、原有嵌入资源和构建脚本；活动 VoWiFi 引擎为 third_party/vowifi-go。所有原作者、LICENSE、THIRD_PARTY_NOTICES 和快照保留。source-manifest.json 根据本次实际源码重新生成，含版本、源码提交及逐文件SHA-256，不沿用旧清单。

Linux 构建工具为 Go 1.27.1、Node24、pnpm11.25.0。进入 source/vohive-plus 执行 sh build-personal.sh；后端可使用既有嵌入资源构建，flags见脚本。运行需要现有codec/PCSC/QMI环境及原数据挂载，不能直接在musl主机运行。私有 config/roaming-operators.json 由用户本机保管，不上传或覆盖。

实际应用源码提交：679beca8b6f9dc0db4158c10b043aa8a463bf8f8。构建时间：2026-12-23T02:08:21Z。程序SHA-256：94f5111d637ed8f6159197a6f31b17d0c1fb4ced990bb88e2e29d7f2f93096a5。公开代码提交以仓库本次源码提交为准，二者分别记录。

后端2777、协议库2566、关键race3073项通过，vet和构建通过；既有可选环境跳过见测试结果。管理健康验证不是实际短信/通话验收，真实送达、长通话、各SIM APDU兼容和字幕准确性仍有局限。前端字节未变，本轮没有前端或手机浏览器测试；045 Vite/Rolldown候选构建阻塞另行处理，不声称安全依赖已升级。

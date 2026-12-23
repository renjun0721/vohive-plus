# VoHive Plus 0.1.46-personal-classic

本次生产升级从 0.1.43 到 0.1.46，仅移植 HiDeck fc85b662db9e935718dae77f231d69df50d045b8 的 PCSC SELECT MF 修复：不请求未使用的 FCP 数据，避免部分卡返回 SW=622F。保留经典 Vue UI、无限设备、现有短信、eSIM 身份隔离、按 SIM 漫游策略及通知功能。原作者 yibaiba 和所有既有许可证、第三方声明保留。

公开源码从此前 0.1.25 补齐至当前完整个人版，包含其间的手机拨号、语音/字幕相关源码和 Vodafone DE MWI 兼容处理；这些继承功能不因本轮单元测试而视为已完成所有运营商实测。Vodafone DE MWI 未读语音信箱指示保持关闭；长期稳定性、字幕错侧/准确性等既有问题仍待确认。未包含私有应用配置、实际漫游白名单、短信数据库、证书或代理凭据。

## 测试和部署

模拟卡回归在旧实现实际复现 SW=622F，补丁后同一测试通过。后端 2777 PASS / 0 FAIL / 3 既有环境 SKIP，协议库 2566 PASS / 0 FAIL，关键 race 3073 PASS / 0 FAIL / 1 既有环境 SKIP。全部使用 -count=1；vet 和 Linux amd64 构建通过。可选跳过为原生音频/外部转码 fixture 和本地字幕模型专用测试，未删除断言。

受控入口完成旧程序、配置及 SQLite 在线一致备份并部署；版本、哈希及原健康 Worker 恢复验证通过。五项管理路径（本机、LAN、Tailscale、本地 HTTPS、公网 HTTPS）返回 200。只读健康不代表全部运营商已注册；原有无 Worker 的设备不计为本轮恢复。

本轮未发送真实短信、QQ/TG 消息、拨号、USSD 或切卡；未完成真实短信送达、双向通话、后台接听、长通话、各 SIM APDU 兼容及字幕准确性验收。所有前端源码和内嵌资源与043逐字节相同；没有重跑前端/手机浏览器测试。此前045的 Vite/Rolldown 安全候选仍有前端构建阻塞，不包含于此版本，未启动开发服务器。

## 构建与安装

完整应用源码位于 source/vohive-plus；使用 Go 1.27.1、Node 24、pnpm 11.25.0 执行 build-personal.sh。保留源码锁文件；第三方源码随包提供。可直接用已嵌入的 web/dist 在 Go 工具链构建后端（具体 flags 见 build-personal.sh）。源码提交与公开仓库提交分别记录，禁止用元数据提交替代实际程序源码。

下载程序或安装包后校验 SHA256SUMS。在现有包含 codec/PCSC 库的个人版 Debian 运行环境使用；程序不能直接在 musl iStoreOS 主机执行。沿用现有配置/数据/设备挂载，部署前须检查无通话、备份旧程序及 SQLite；本项目生产仅使用 maintenance/deploy-tested-upgrade.sh 受控入口。安装包不包含用户数据或运行镜像；runtime Dockerfile 以已有干净 vohive-plus-personal:0.1.25 为基础，不是从生产容器 commit。

- 实际应用源码提交：679beca8b6f9dc0db4158c10b043aa8a463bf8f8
- 构建时间：2026-12-23T02:08:21Z
- 程序 SHA-256：94f5111d637ed8f6159197a6f31b17d0c1fb4ced990bb88e2e29d7f2f93096a5
- 完整源码清单：source-manifest.json

切卡策略/修订与身份恢复、QMI 冷启动/射频重置、MNC 扫描、DITO 短信时区及新通话功能未混入此小补丁，需独立适配与相应实卡/通话验证。

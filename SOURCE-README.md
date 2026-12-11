# 完整源码与个人版恢复

当前源码为 **VoHive Plus 0.1.25-personal-classic（2026-12-11）**，从 0.1.22 完整个人版选择性升级，保留手机界面、无限设备、工作流、giffgaff 恢复/Via 修复、QQ/TG 通知、USB 拓扑、AT/QMI、eSIM 和卡策略。

本轮包括 QMI 短信 PDU 边界修复、PCSC 精确读卡器/卡槽绑定和原子占用、IMS 普通 TCP 兼容。详见 [升级与验证说明](releases/0.1.25/README.md)。生产配置、短信数据库、证书私钥和代理凭据不在公开源码中；历史恢复附件保持原样。

`source/vohive-plus/` 包含完整 Go/Vue/第三方源码、锁文件、既有前端嵌入资源和构建脚本。活动 VoWiFi 引擎是 `third_party/vowifi-go`；旁边 `.v112` 是保留快照。`source/router-ui/`、`source/https/`、`source/router-network/` 和 `source/deployment/` 保留既有非敏感部署资料。`source-manifest.json` 对实际发布文件逐项列出大小与 SHA-256。

## 构建

Linux 使用 Go 1.27.1、Node 24、pnpm 11.25.0：

```sh
cd source/vohive-plus
sh build-personal.sh
cd ../deployment
cp ../vohive-plus/personal-dist/vohive-plus_linux_amd64 .
docker build -f Personal.Dockerfile -t vohive-plus-personal:0.1.25 .
```

运行环境使用带原有语音库、QMI 和 PCSC 支持的 Debian。个人数据库沿用 vohive-plus-final.db；复用原配置、数据、日志和设备挂载，同一批 SIM 不得由两套程序同时控制。升级前应保存旧程序、配置并进行 SQLite 在线一致备份，保留原 SIM 飞行/仅 VoWiFi/漫游限制策略。读卡器还需要 pcscd 进程及 USB 设备访问；安装驱动不等于后台服务已运行。

本轮程序 SHA-256：d49673cf3a9129169462f4a606361fdda864d15e4800b4bcf6dfccd14b691aad。完整源码内部提交：c5a588b326b9b3193c5d84d92e3b40733b093dfd。GitHub 当前代码提交见仓库历史；不将内部提交与公开提交混为一谈。

## 验证范围

后端 2739 PASS / 0 FAIL / 2 音频专用环境 SKIP；核心 race 3672 PASS，QMI race 543 PASS，完整 IMS race 990 PASS，giffgaff/Via 20 轮回归 220 PASS，语音 race 266 PASS；既有 Groundwire 桥接 10 项 race 和 vet 通过。另在新镜像运行 AMR/AMR-WB/MP3 合成音频检查，外部录音样本未配置。前端字节未变，本轮未重建前端或重新进行手机浏览器测试。

本轮没有代发真实短信、QQ/TG 通知、USSD 或电话；单元测试和只读管理健康检查不替代真实送达及长通话验收。没有加入另一套 Asterisk 引擎，也没有把未闭环的网络退避实现直接部署。

所有原作者、许可证和第三方声明保留。HiDeck 选取提交为 d10d7769a7dc9f7370fdb29c9f48b204f83930a0。现有分流规则和历史恢复附件不因源码升级而替换。

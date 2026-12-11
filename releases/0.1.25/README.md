# VoHive Plus 0.1.25-personal-classic

基于正在使用的 0.1.22 个人版完整源码选择性升级，保留手机界面、无限设备、工作流、giffgaff 恢复/Via 修复、卡策略和通知功能。未整体覆盖 HiDeck/VoCat 文件。

- 合入 HiDeck 最终 QMI 短信 PDU 边界修复，防止错误地址头或声明长度被误解析。
- 精确绑定 USB 读卡器及卡槽；并发启动时原子认领读卡器，后端关闭后才释放，避免拔插重编号和旧任务迟到清理导致错绑或重复占用。
- IMS 监听、普通拨号和源地址绑定拨号明确使用普通 TCP，避免 Go 的 MPTCP 默认值与本机 TCP_MAXSEG 设置不兼容。不更改主机网络或全局 MPTCP 设置。
- 会话过期测试消除外部 DNS 依赖，保留并加强过期断言；RTCP 测试等待转发统计完成后再断言。

最终后端 2739 PASS、0 FAIL、2 个音频专用环境 SKIP；核心 race 双轮 3672 PASS；QMI race 三轮 543 PASS；完整 IMS race 990 PASS；giffgaff/Via 保留回归 20 轮 220 PASS；语音 race 266 PASS；Groundwire 既有桥接 10 项 race、vet 通过。另在隔离的新镜像中用合成音频验证 AMR、AMR-WB 和 MP3；未配置的外部录音样本测试仍未执行。前端字节未改变，未重建前端。首次 IMS/MPTCP 与 RTCP 时序失败均修正后复测，不把初次尝试描述为全绿。

没有代发真实短信、通知、USSD 或测试电话；真实短信送达和长通话质量仍需用户验收。没有接入第二套 Asterisk 引擎，也未采用 pagecat 尚未闭环的退避实现。

源码源提交：c5a588b326b9b3193c5d84d92e3b40733b093dfd。程序 SHA-256：d49673cf3a9129169462f4a606361fdda864d15e4800b4bcf6dfccd14b691aad。

构建：Linux Go 1.27.1、Node 24、pnpm 11.25.0，运行 `sh build-personal.sh`。须使用带原有语音库的 Debian 运行环境；生产配置、短信数据库、证书和代理凭据不包含在源码中。保持同一批 SIM 仅由一套程序控制。

选取上游：HiDeck d10d7769a7dc9f7370fdb29c9f48b204f83930a0，原作者及许可证保留。pagecat/vowifi_gateway 只作架构审计，没有复制其 Python/Asterisk 引擎。

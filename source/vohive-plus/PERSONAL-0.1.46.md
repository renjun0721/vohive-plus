# 0.1.46-personal-classic

基于实际运行的 0.1.43-personal-classic（fe4876169e70323ac039b948867262ba4417ff7a）。

选择性适配 HiDeck fc85b662db9e935718dae77f231d69df50d045b8：PCSC 选择 MF 时以 P2=0x0C 不请求未使用的 FCP，移除 Le。回归 select_mf_test.go 来自该上游补丁（作者 yibaiba <946100224@qq.com>）；保留原作者及项目 MIT 许可证。未移植上游其他 ICCID 解码变更。

旧实现的模拟卡回归实际失败 SW=622F；候选必须通过相同回归、安全状态错误保留、全套后端、并发及 vet。真实读卡器健康仅按受控部署入口核验；不代表对全部 SIM 的 APDU 或真实短信/通话完成验收。

所有 Vue 源码和内嵌资源沿用043，不包含未通过生产前端构建的045 Vite安全候选。切卡策略重构、QMI冷启动/射频恢复、MNC扫描、DITO短信时间、宽带/Telegram通话、自动接听/播报及其他专项变化另行评估，不在此补丁范围内。

构建：build-personal.sh；Linux amd64 运行时须保留既有 codec/PCSC 库。维护测试证明、实际构建时间和二进制哈希随发布提供。

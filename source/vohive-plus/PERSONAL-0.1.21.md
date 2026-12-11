# VoHive Plus 0.1.21-personal-classic 候选

以可构建 0.1.20-personal-classic（本地提交 d1161487dd2adc7f91cc161b8fb01a1069a72fbd）为基线，增量适配 HiDeck v2.1.45 的 PR #122 与 #123；未整体覆盖上游文件或更新其他上游功能。当前为候选，未部署、未发布 GitHub Release。

## 改动

- runner 的取消请求、退出确认和本地资源清理分开处理。重复 Stop 共享一次释放任务，每个调用者使用自己的等待期限；超时保留旧实例和状态/取消入口，拒绝新旧任务重叠使用 SIM。
- SWu session 支持异步停止和有界等待；IMS 停止取消并等待 P-CSCF 恢复；迟到的 service、session、voice handle 不得重新装入已停止的实例。保留清理错误，不把超时当成功。
- 个人版模组重建、移除、扫描恢复和手动重启入口先停止旧 VoWiFi。旧任务未退出则保留 Worker，不发送重启命令、不关闭硬件。保留个人 AT/QMI 重启选择和 Worker 代际校验。
- eSIM 的可失败前置回调移到 AID 查找及 LPA 打开之前。旧 VoWiFi 未退出时中止，不动身份、射频或 profile。Lebara UK 或未知目标的关射频失败时中止，并走现有快照恢复；其他卡保留原射频失败容错。
- 必要依赖只加入每设备状态锁、命令失效边界及晚到事件代际保护；不引入新版原生 modemvoice 架构或 SUBSCRIBE 跨实例重试策略。上游拆分的 SIM removal 保护适配进个人 Pool 入口。
- 回归测试暴露 0.1.20 同样存在的停止死锁：周期 REGISTER 维护可能等待 registerMu，而持锁者在 StopCurrent 中等待维护退出。仅对周期维护增加可取消的排队锁；显式 REGISTER 与 P-CSCF 恢复的既有所有权规则不变。

## 个人定制保护

经典 Vue 源码、无限设备模块、backend AT、QMI、通知、数据库、phone、OpenWrt 和打包模块逐字节不变。保留 USB 拓扑识别、AT/QMI 路径、AID fallback、USSD、漫游白名单和 Worker 代际策略、QQ/TG、经典短信换行、未插入显示。未修改生产配置、私有卡数据、网络规则、LuCI 开关或日志定制。

## 验证边界

候选执行前端 269 项测试、类型检查及构建；后端/API/device/db/notify/eSIM/phone/VoWiFi、生命周期和底层停止并发回归及 vet。个人新增用例验证旧 runner 未退出时 Worker 不得关闭、退休事件不得覆盖新实例。最终命令、结果和哈希以候选目录 audit 与 test-proof.json 为准，不以本说明替代执行证据。

完整 IMS 套件中的六项 TCP MSS 用例在当前测试环境失败，同机旧版也全部失败；未删断言、未把它们标为通过。初次后端的 WebRTC PCMA 收听用例遇到 3 秒 ICE connecting 超时，保留原结果并复测。相关限制必须随候选报告交付。

本轮不接入候选到真实模组，不发短信、通知或拨号，不切 eSIM 或重启硬件。多模组实卡收发、QQ/TG 实际送达、真实通话及奇游/PassWall/Tailscale 三者同时运行的验收仍需安排。奇游在本轮开始即未运行；不能以只读检查冒充完整共存验收。生产保留 0.1.20。

上游作者：BFNOC 及 HiDeck / vowifi-go 原作者；原许可与第三方声明完整保留。
来源：https://github.com/yibaiba/hideck/pull/122 （runner exit），https://github.com/yibaiba/hideck/pull/123 （Lebara radio abort）。上游整合固定提交 bc42b3a71cb1bef61c88d3e4930281aefcdb450f。

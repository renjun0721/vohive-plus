# VoHive Plus 0.1.34-personal-classic

基于0.1.33完整个人版。PC/SC设备首次读取SIM身份失败时，若错误明确为无有效ICCID或无USIM，并且只读EID探测确认有效32位数字eUICC身份，则保留设备和eSIM管理器，以便管理尚未启用配置文件的eSIM卡。不会伪造ICCID/IMSI，不将PIN、卡片移除或传输失败当成正常SIM。正常SIM注册及PIN重试保护保持。

包含条件回退、EID确认/读取失败、普通卡、PIN保护等回归。前端资产与0.1.33一致；热插拔兼容由独立pcscd服务提供，见项目maintenance/20261213-pcsc-new-readers-hotplug.md。

经EID确认的空白卡，其短信联系人接口明确返回空列表；不会读取其他卡历史，发送短信仍须具备有效SIM身份。启用号码后自动恢复正常身份处理。

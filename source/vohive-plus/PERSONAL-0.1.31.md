# 0.1.31-personal-classic 候选

以完整0.1.30源码为基线，保留全部个人定制、经典界面、USB/AT/QMI、通话保护及独立Groundwire全设备桥接源文件。

仅对 giffgaff_23410 / smart_ph_51503 提前刷新已有reginfo订阅：最长90秒刷新一次，但不缩短协商Expires、不重建REGISTER/IPsec SA，不改变MWI或其他运营商。失败仍受原Retry-After、永久拒绝及退避机制约束。标准依据为RFC6665 §4.2.1.2：接受刷新后通知方应立即发送NOTIFY。本候选试图让常在3–5分钟无下行后关闭的reverse TCP流获得正常业务下行流量，不重新加入历史已验证无效的port-s CRLF。

此为可回退的运营商兼容实验；单元/竞态测试不能证明远端运营商实际会保持连接，必须记录部署后连续观察结果。若仍反复关闭或引入拒绝/退避，撤回实验，不宣称物理SIM故障已修复。不隐藏SIM/IMS/SMS状态、不改代理路线、不停止PassWall，不重启独立Groundwire桥接。

验证：运营商/短期Expires/MWI隔离；真实订阅状态转换、保持dialog/CSeq/Expires；503的Retry-After及有效期限保护；原IMS/语音竞态回归及主程序发布门禁。真实长通话与短信验收仍需单独完成。

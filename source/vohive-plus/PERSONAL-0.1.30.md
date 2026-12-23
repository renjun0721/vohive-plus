# 0.1.30-personal-classic

在设备列表每张卡的状态徽标下显示 Groundwire 拨号前缀（例如“拨号 *1*”）。按稳定设备ID匹配，不依赖名称、排序或是否在线；未配置路由的设备不显示。

前缀映射从当前独立桥接配置的非敏感dial_routes提取，后续变更桥接路由时应同步web/src/utils/groundwireDialPrefixes.ts。卡片只展示编号，不改变拨号、设备选择、状态判定或后端逻辑。

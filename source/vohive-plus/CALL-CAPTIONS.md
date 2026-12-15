# 网页实时双语字幕

设置页的“实时双语字幕”可选择本机离线、千问或豆包。保存后在“通话”页查看对话框；网页电话和经 VoHive 的 Groundwire 使用同一原声采集点。接听可以继续使用 Groundwire，字幕在 VoHive 网页查看。普通手机蜂窝通话没有经过 VoHive 媒体时无法采集。

此功能不合成语音、不替换或静音通话原声。用户已暂停研究的语音互译继续关闭，旧实现保留但不再显示原译音设置入口。两种功能互斥，服务端同步校验。识别或翻译失败只影响字幕，页面保留已识别原文并提示错误。

## 使用

1. 刷新 VoHive 网页，进入“设置 → 实时双语字幕”。
2. 选择服务，配置必要参数，开启总开关并保存。默认为关闭、本机离线。
3. 通话接通后打开“通话”页。对方和我分开显示识别原文；英文译为中文，中文译为英文，原文与译文上下对照。双方可中英切换，语种由识别结果判断，混合句可能判断不准。
4. 中间识别结果在同一气泡更新，停顿后定稿。云端对中间稿的翻译最多约2秒触发一次，定稿必触发；译文按供应商流式结果更新。慢请求的旧译文不会覆盖新原文。
5. 可关闭自动跟随、清空字幕或关闭总开关。设置对当前及后续 VoHive 通话生效；网页关闭并不会自动关闭已保存的总开关。

字幕仅保留在服务端内存，最多200条且不超过1小时；重启或清空删除，不写进通话数据库、录音文件或转写日志。多个已登录管理网页可读取同一临时字幕，已有鉴权保护全部配置和字幕接口。API 响应设置 no-store，不写浏览器持久存储。

## 本机离线

使用已有 SenseVoice Small int8 + OPUS-MT/CTranslate2 int8，字幕链路不调用 TTS。已安装原语音翻译模型的设备无需再下载权重。容器启动方式见 `services/local-translation/README.md`；0.1.39镜像新增 localhost `/v1/captions`，`/health` 增加 `captions:true`。服务只接受回环连接，拒绝浏览器 Origin；最多两条流即一通双向电话，推理单工作线程，音频队列有界。

在语音活动期间约每1秒对当前分段重新识别；约0.55秒停顿后定稿，长句分段。局部识别会修订，不是严格逐字流式模型。实际延迟取决于硬件、通话音质和内容。原 OPUS-MT 歧义与模型许可限制仍适用，见本地服务 README。

## 千问

配置百炼实时 ASR WebSocket 地址和模型（预设 `fun-asr-realtime`）、ASR API Key，另填 Qwen-MT 的完整 `chat/completions` 地址、模型及翻译 API Key。相同地域且两模型均授权时可填相同密钥；识别与翻译仍为独立配置。支持控制台给出的业务空间域名。预设旧域名为官方兼容入口，请按账户实际地域/业务空间修改。

ASR 使用 run-task → task-started → 二进制16kHz单声道PCM，处理句子中间及最终事件；翻译使用 `translation_options` 与流式 Chat Completions。普通聊天模型不能直接当作实时 ASR。

依据：[百炼实时 ASR 接入](https://help.aliyun.com/en/model-studio/fun-asr-realtime-websocket-api)、[客户端事件](https://help.aliyun.com/en/model-studio/fun-asr-client-events)、[服务端事件](https://www.alibabacloud.com/help/en/model-studio/fun-asr-server-events)、[Qwen-MT](https://help.aliyun.com/zh/model-studio/machine-translation/)。

## 豆包

语音识别与方舟文字模型的凭据、开通权限分别配置。语音新版凭据填写 API Key、Resource ID，App ID留空；旧版填写 App ID 和 Access Token。语音服务地址、资源 ID 必须匹配控制台已开通的模型/计费方式。方舟部分填写完整 `chat/completions` 地址、已开通的 Model ID 或 ep 接入点 ID，以及方舟 API Key。

语音使用火山流式二进制协议（序号、gzip、JSON初始化/PCM音频），处理 utterances/definite；文字使用方舟 Chat Completions 流式输出、关闭深度思考，仅发送当前句，不发送完整历史。错误消息不包含供应商原始响应或语音原文。

依据：[豆包流式语音 API](https://www.volcengine.com/docs/6561/1354869)、[语音协议示例](https://console.volcengine.com/ark/region:cn-beijing/docs/agent-plan-personal-voice-model)、[方舟 Chat API](https://docs.volcengine.com/docs/ark/chat-api?lang=en)。

## 验证界限

云端真实调用需要用户在网页保存自己的有效凭据；未提供凭据时只能验证官方协议的本地模拟服务、鉴权与二进制/流式解析，不能声称云端实账号已验收。本地可以用已下载的真实模型和固定合成电话音频离线验证。实卡双方字幕仍应由用户手动通话验收，不自动拨号或发送短信。

可复现实模型RTP测试：设置 `VOHIVE_CAPTION_SYNTHETIC_FIXTURES` 为固定8kHz/PCM16合成样本目录（input-0-en.wav、input-6-zh.wav），启动本地模型服务，然后执行 `go test -v -run TestCaptionsWithActualLocalModelsAndTelephoneRTP ./internal/phone`。不传此变量时该环境依赖测试明确跳过，其余协议/媒体/接口测试正常执行。

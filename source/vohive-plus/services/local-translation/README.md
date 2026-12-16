# VoHive 本机离线通话翻译（候选）

默认不改变 VoHive 的翻译开关或正在运行的电话实例。此目录提供独立模型服务：Silero VAD 分段 → SenseVoice Small int8 识别 → OPUS-MT/CTranslate2 int8 中英翻译 → Matcha-TTS/Vocos 播报。模型下载、转换完成后，识别/翻译/播报无需互联网或云端密钥。

最初评估的轻量及标准双语 Zipformer 在这批8 kHz 电话样本上出现英文漏词、空识别和否定句错误，故未作为交付默认模型。换为 SenseVoice 后保留相同测试句继续验证；失败尝试保存在维护证据，不作为成功测试。分段识别在说话停顿约0.55秒后处理，连续长句最多约6秒分段；不是逐字同声传译。

## 安装与启动

在 iStoreOS 项目候选源码的本目录执行：

```sh
sh run-local.sh build
sh run-local.sh prepare
sh run-local.sh start
sh run-local.sh status
```

模型默认放在 `/mnt/sata2-4/vohive-local-translation/models`，不放进项目 Git、Docker 镜像或主应用配置。可通过 `VOHIVE_LOCAL_TRANSLATION_DATA` 指定数据目录。下载器核对 `models.lock.json` 的 SHA-256，保留上游 README/LICENSE；转换原始 Marian 权重只用 NumPy/CTranslate2，不安装 Torch，不执行下载包里的 shell 脚本。下载原包和转换文件会占用数GB空间。

服务仅监听服务器回环地址 `127.0.0.1:18778`，最多两个翻译流，对应一通双向通话。启动脚本限制2个CPU、2300MiB内存、256进程；以非root用户、只读文件系统、只读模型挂载及去除容器capabilities运行，采用 Docker `unless-stopped` 自动重启策略，随 Docker 启动恢复；用户显式执行 stop 时仍停止。start 可恢复已停止的本服务容器并保存策略。主 VoHive 容器需使用既有host网络才能访问同一回环地址。脚本不改路由、防火墙、代理或SIM策略。

运行候选 VoHive 后，在“设置 → AI中英通话翻译”选择“本机离线”，检查服务状态，选择方向/开关并保存。预设地址为 `ws://127.0.0.1:18778/v1/realtime/translations`，模型为 `vohive-local-opus-mt`。这里的回环地址指 VoHive 服务器；手机只访问原有受认证管理API。已有云端密钥会保留，但不会随本机模型请求发送。

停止模型服务：

```sh
sh run-local.sh stop
```

停止服务时已开启方向将暂时无声，请在VoHive关闭翻译恢复原声。模型服务不重启或替换主VoHive，也不会自行拨号。请在真实电话验收后再部署主候选版本；当前生产仍为0.1.36。

## 数据处理与限制

模型服务不写通话音频、转写或译文日志，不接受浏览器Origin，服务端会丢弃本地推理库可能含原句的原生错误输出，对外仅返回通用错误。任务队列、输入积压和译音积压均有界，容量不足或处理失败会报错，不自动回退云端。断开连接会清除待播音频；已经开始的本地计算可能完成，但结果不会再发出。原有VoHive通话录音策略仍适用。

本轮仅测试固定合成语音和本机回环接口，包含8kHz/μ-law电话音质转换。未做真实giffgaff/Tello/Groundwire译音通话，未对不同口音、背景噪声、真实丢包做充分验收。样本中否定句可保留，但OPUS-MT仍存在用词歧义，例如英语“pounds”可能被译作重量“磅”，appointment可能译为“约会”；功能有输出不等于所有译文准确。

## 复现测试

```sh
# 协议、队列、隐私与连续重采样；禁网运行。
docker run --rm --network none vohive-local-translation:0.1.38 python -m unittest -v test_server test_resampling
# 固定合成语音；输出只包含脚本中的公开测试句。
docker run --rm --network none --cpus=2 --memory=2300m \
  -v /mnt/sata2-4/vohive-local-translation:/data \
  vohive-local-translation:0.1.38 python benchmark.py
# 运行模型服务后，测试实际WebSocket流与双向并发。
docker run --rm --network host --cpus=1 --memory=512m \
  -v /mnt/sata2-4/vohive-local-translation:/data \
  vohive-local-translation:0.1.38 python smoke.py
```

`benchmark_segments.py`检查同一批样本经过真实语音分段后的识别和翻译。`tools/check-client`可在Go源码根目录通过`go run ./services/local-translation/tools/check-client -english <英文8kHz单声道PCM16.wav> -chinese <中文同格式.wav>`验证实际Go翻译客户端的两个并发方向及关闭后清空译音。请使用合成样本；这些测试工具会保存其测试音频和文字，服务端运行逻辑不会保存通话。

在N150/8GB、模型服务最多2CPU的本机测试里，进程内存峰值约0.92GiB；固定合成短句在WebSocket串行测试中，输入结束后约1.05–1.51秒出现首段译音，Go客户端双向并发约1.33–1.38秒。以上是本轮合成样本测量，不是实卡通话保证或完整质量评测。

## 来源与许可

代码、运行库和权重分别遵守其上游许可，不能将仓库代码许可直接套到全部模型：

- [sherpa-onnx](https://github.com/k2-fsa/sherpa-onnx)、[SenseVoice本地接口](https://k2-fsa.github.io/sherpa/onnx/sense-voice/python-api.html)。固定使用1.12.28，与当前Matcha模型的eSpeak前端兼容；2.0.4与这份旧英语模型包的词典接口不兼容，测试错误日志保留。
- [Silero VAD](https://github.com/snakers4/silero-vad)、[SenseVoice](https://github.com/FunAudioLLM/SenseVoice)。具体转换权重和文件摘要见模型锁文件。
- Helsinki-NLP [英译中](https://huggingface.co/Helsinki-NLP/opus-mt-en-zh)、[中译英](https://huggingface.co/Helsinki-NLP/opus-mt-zh-en)。模型卡分别标注Apache-2.0、CC-BY-4.0；原始下载包中的LICENSE一并保留。
- [CTranslate2及原始OPUS权重转换](https://opennmt.net/CTranslate2/guides/opus_mt.html)。
- [Matcha模型/Vocos](https://k2-fsa.github.io/sherpa/onnx/tts/pretrained_models/matcha.html)。中文Baker模型上游注明训练数据仅供非商用，本候选用于个人实验，未将权重重新上传或发布为通用商业包。

## 实时文字字幕（0.1.39）

`/v1/captions` 提供双语文字中间稿和定稿，不调用TTS。开启方式及国产云端配置见项目 `CALL-CAPTIONS.md`。`run-local.sh` 当前使用0.1.39镜像；旧语音互译仍保持关闭，不因启动字幕服务而开启。

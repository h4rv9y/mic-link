# MicLink Desktop 技术与实现方案

## 1. 文档状态

本文档是新版桌面应用的设计基线。MyGo 原生 UI 已按 `prototype/index.html` 实现，当前仅使用演示数据；音频采集、设备发现和网络传输尚未接入。

旧版保留：

- `windows/MicRelay/`：C# + NAudio 的 Windows 发送端。
- `macos/receiver.py`：Python + sounddevice 的 macOS 接收端。

新版计划放在 `desktop/`，与旧版源码共存。旧版和新版默认都使用 UDP 5000，不能在没有调整端口的情况下同时运行音频会话。

## 2. 产品目标

新版是一套 Windows / macOS 桌面应用，每台机器都具备两种能力：

1. 把本机麦克风共享给另一台机器。
2. 把另一台机器的麦克风作为本机音频输入使用。

目标组合：

| 麦克风所在机器 | 使用麦克风的机器 | 接收端虚拟设备 |
| --- | --- | --- |
| Windows | macOS | BlackHole |
| macOS | Windows | VB-CABLE |
| Windows | Windows | VB-CABLE |
| macOS | macOS | BlackHole |

应用还应支持仅通过本机扬声器试听；这种模式不要求安装虚拟声卡。

核心体验：

- 同一套代码分别构建 Windows 和 macOS 应用。
- 自动发现局域网设备，也允许手动输入 IP。
- 点击发起请求，另一边明确同意后才开始采集和发送。
- 任意方向建立连接，并可同时维护一条出站和一条入站会话。
- 应用只检测 BlackHole / VB-CABLE，不自动安装驱动或修改系统默认音频设备。
- 正常局域网环境下，端到端音频延迟目标小于 200 ms。

## 3. 范围划分

### 首个可用版本

- MyGo 原生界面。
- 本机物理麦克风采集。
- 远端麦克风接收。
- 48 kHz / 16-bit / mono PCM over UDP。
- 手动 IP 连接。
- mDNS 自动发现。
- 双向发起、对端授权、拒绝、超时和忙碌状态。
- BlackHole / VB-CABLE 检测与安装引导。
- 一条出站会话和一条入站会话。
- 一对一音频路由、音量和电平显示。
- 断线检测、停止和完整资源清理。

### 后续扩展

- 一拖多和多路混音。
- Mixline 式拖拽音频路由画布。
- 本机应用音频采集。
- 多对多设备分享。
- 可信设备长期保存和自动授权。
- TLS 控制通道、设备指纹验证和音频加密。
- 完整双向通话所需的回声消除、降噪和自动增益。

首版的数据模型保留扩展能力，但不提前实现这些功能。

## 4. 技术选型

| 模块 | 选择 | 理由 |
| --- | --- | --- |
| 桌面界面 | MyGo Native UI | 全部使用 Go，不需要 HTML、Bun 或 WebView 前端，适合工具型应用 |
| 音频设备 | malgo / miniaudio | 同一 API 支持 WASAPI、CoreAudio、设备选择、格式转换和重采样 |
| 自动发现 | mDNS / DNS-SD | 适合局域网服务发现，Windows 和 macOS 都可使用 |
| Go 发现库 | grandcat/zeroconf | 纯 Go，提供服务注册、浏览和解析 |
| 配对控制 | TCP | 请求、授权、开始、停止和错误消息需要可靠送达 |
| 音频传输 | UDP | 低延迟，允许少量丢包，不重传音频 |
| 配置 | JSON | 保存设备名称、设备 ID、音频设备和端口，无需数据库 |
| 应用目录 | desktop/ | 与旧版隔离，统一维护跨平台代码 |

### 4.1 MyGo 版本

调研时最新版本为 `v1.0.0-beta.14`，要求 Go 1.27 以上。项目开始时应固定 Go 和 MyGo 版本，避免 Beta 阶段 API 变化引入额外不确定性。

Native UI 不需要前端工具链。MyGo 的窗口、Signals、通知、托盘、权限引导、单实例锁和打包能力均可直接利用。

### 4.2 为什么首版选择 malgo

MyGo 的 `audiocapture` 插件已经明确支持：

- Windows WASAPI shared mode。
- macOS CoreAudio。
- 重采样、声道转换、PCM16、环形缓冲和电平统计。
- 零 CGO。

但 MyGo 的 `audio` 播放模块目前只支持系统默认输出，没有公开 API 指定 BlackHole。首版不能只依赖这两个模块完成目标。

malgo 可以统一处理：

- Windows 物理麦克风采集，显式配置 `malgo.Shared`。
- macOS 物理麦克风采集。
- BlackHole / VB-CABLE 设备枚举和指定输出。
- 48 kHz / 16-bit / mono 格式转换。

代价是音频部分需要 CGO：

- Windows 构建需要 MinGW。
- macOS 构建需要 Xcode Command Line Tools。
- 在各自平台或 CI 上分别构建，避免把跨平台 CGO 交叉编译作为首版目标。

后续如需移除 CGO，可评估“MyGo audiocapture + 自定义 CoreAudio 输出模块”，但不放在首版关键路径上。

## 5. 总体架构

```text
MyGo Native UI
      ↓ 用户操作 / 状态展示
App Controller
      ↓
Session Manager
      ├── Discovery：mDNS 注册、发现、离线清理
      ├── TCP Control：授权、开始、停止、心跳、错误
      └── Audio Graph：音频源、路由、音频目标
              ├── LocalMicrophone
              ├── RemoteMicrophone
              ├── PhysicalOutput
              ├── VirtualMicrophone
              └── NetworkOutput
```

界面不直接操作音频设备和网络。所有操作由控制器和会话管理器协调，界面只订阅状态快照。

### 5.1 角色属于会话，不属于应用

不设置全局“发送模式 / 接收模式”。每个应用维护：

```text
本机应用
├── 出站会话：本机麦克风 → 远端机器
└── 入站会话：远端麦克风 → 本机输出设备
```

首版最多允许一条出站和一条入站会话，可以同时存在。

双向同时使用采用两条独立的单向会话，每条会话拥有独立的：

- 会话 ID 和授权状态。
- UDP 序列号和媒体时间戳。
- 抖动缓冲区。
- 电平和网络统计。
- 开始、停止、错误和清理状态。

## 6. 音频图模型

借鉴 Mixline 的核心抽象，把音频系统建模为“音频源—路由—音频目标”。网络只是图中的一条边，不是独立的一套业务逻辑。

### 6.1 音频源类型

- `LocalMicrophone`：本机物理麦克风。
- `RemoteMicrophone`：通过当前入站会话收到的远端麦克风。
- `ApplicationAudio`：后续扩展的本机应用音频。

### 6.2 音频目标类型

- `PhysicalOutput`：本机耳机或扬声器。
- `VirtualMicrophone`：BlackHole 或 VB-CABLE。
- `NetworkOutput`：通过当前出站会话发送给远端。

### 6.3 逻辑数据结构

```text
AudioSource
- ID
- Type
- DeviceID / SessionID
- Format
- Enabled

AudioDestination
- ID
- Type
- DeviceID / SessionID / PeerAddress
- Format
- Enabled

AudioRoute
- SourceID
- DestinationID
- Gain
- Muted
```

首版只启用一条有效路由，后续可以扩展为：

```text
LocalMicrophone ──┬──→ NetworkOutput
                  └──→ 本机耳机

RemoteMicrophone ──┬──→ BlackHole / VB-CABLE
                   └──→ 本机耳机
```

### 6.4 内部音频格式

音频图和后续混音统一使用 48 kHz / float32。网络边界仍使用 48 kHz / int16 / mono：

```text
音频源 → float32 路由 → int16 mono → UDP
UDP → int16 mono → float32 路由 → BlackHole / VB-CABLE / 扬声器
```

首版只有单路音频时保持处理简单，不提前实现复杂混音器。

## 7. 平台音频策略

### 7.1 Windows 发送

- 使用 malgo 的 WASAPI 后端。
- 显式使用 `malgo.Shared`，禁止独占模式。
- 默认选择系统默认物理麦克风，也允许用户指定输入设备。
- 必须验证 TeamSpeak、Zoom、游戏或录音机可以同时使用同一麦克风。

### 7.2 macOS 发送

- 使用 CoreAudio 采集本机麦克风。
- 配置 `NSMicrophoneUsageDescription`。
- 未授权时显示系统权限处理指引。

### 7.3 macOS 接收

- 自动枚举名称包含 BlackHole 且支持输出的设备。
- 检查输入端和输出端是否存在，以及 48 kHz 是否可用。
- 应用写入 BlackHole 输出端，第三方应用选择 BlackHole 输入端。

### 7.4 Windows 接收

- 虚拟麦克风模式使用 VB-CABLE。
- 应用写入 `CABLE Input` 播放端。
- 第三方应用选择 `CABLE Output` 录音端。
- 仅试听时可以直接选择本机扬声器，不要求 VB-CABLE。

## 8. 虚拟声卡检测与安装引导

应用不执行驱动下载、安装、卸载或系统默认设备切换，只提供检测、提示、官方链接和重新检测。

官方入口：

- BlackHole：https://github.com/ExistentialAudio/BlackHole
- VB-CABLE：https://vb-audio.com/Cable/

### 8.1 检测状态

- 已就绪。
- 未安装。
- 只检测到部分输入/输出回路。
- 采样率不匹配。
- 设备存在但无法打开。
- 权限或驱动异常。

### 8.2 BlackHole 检查

- 名称匹配 BlackHole。
- `max_output_channels > 0`。
- 输出端和输入端均可用。
- 48000 Hz 可打开。

### 8.3 VB-CABLE 检查

- 播放端 `CABLE Input` / `VB-Audio Virtual Cable` 存在。
- 录音端 `CABLE Output` 存在。
- 输出通道可用。
- 48000 Hz 可打开。

### 8.4 用户操作

缺少设备时显示平台对应的说明和按钮：

```text
[打开官方安装页面] [重新检测] [取消]
```

安装后点击“重新检测”即可继续。检测到多个候选输出时由用户选择，不自动修改系统默认设备。

## 9. 连接向导

用户点击“使用它的麦克风”后：

```text
选择远端设备
  ↓
选择本机使用方式
  ├── 作为虚拟麦克风，供第三方应用使用
  └── 仅通过扬声器试听
  ↓
检查本机接收条件和音频格式
  ↓
发送连接请求
  ↓
对端检查麦克风与权限并同意
  ↓
接收端打开输出设备
  ↓
发送端启动麦克风采集
  ↓
开始 UDP 音频传输
```

连接请求携带：

- `receiveMode: virtualMicrophone | speakers`
- 输出设备 ID
- 音频格式
- 请求 ID 和会话 ID
- 协议版本

发送端只有在收到接受消息后才启动采集。接收端输出设备打开失败时返回明确错误，不产生音频流。

## 10. 自动发现

### 10.1 服务定义

```text
服务类型：_miclink._tcp.local
控制端口：TCP 5001（默认）
音频端口：UDP 5000（默认）
mDNS：UDP 5353
```

广播元数据：

- 持久化设备 ID。
- 用户可配置的设备名称。
- 应用版本和协议版本。
- 控制端口。
- 支持的能力：发送、接收、虚拟麦克风输出。

### 10.2 设备列表维护

- 按设备 ID 去重，避免多网卡产生重复项。
- 根据 `lastSeen` 和 TTL 清理离线设备。
- 显示名称、IP、在线状态和能力。
- mDNS 不可用时提示原因并保留手动连接。

自动发现只提供设备元数据，不代表已经获得麦克风授权。

## 11. 配对与控制协议

### 11.1 双向发起

发送端主动：

```text
Windows：把我的麦克风发送到这台 Mac
Mac：显示是否允许 Windows-PC 发送麦克风
```

接收端主动：

```text
Mac：请求使用 Windows 的麦克风
Windows：显示是否允许 MacBook 使用本机麦克风
```

授权弹窗必须显示设备名称和明确的音频方向。

### 11.2 控制消息

- `ConnectRequest`
- `ConnectAccept`
- `ConnectReject`
- `ConnectBusy`
- `Start`
- `Stop`
- `Ping`
- `Pong`
- `Error`

消息包含协议版本、请求 ID、会话 ID、设备 ID、方向、音频格式、UDP 地址端口和随机会话令牌。

### 11.3 状态与超时

- 授权请求 30 秒超时。
- 对端忙碌时返回 `ConnectBusy`。
- 拒绝和超时不启动音频资源。
- TCP 心跳用于连接状态检测。
- 音频超过约定时间未到达时，接收端输出静音并显示中断。
- 网络短暂中断可恢复当前已授权会话；用户主动停止后不自动重启麦克风。

## 12. UDP 音频协议

### 12.1 PCM 格式

```text
采样率：48000 Hz
位深：16-bit signed little-endian
声道：mono
帧时长：10 ms
每帧样本：480
每帧 PCM：960 字节
```

### 12.2 包头

在旧版裸 PCM 基础上增加：

```text
Magic / Version
MessageType
SessionID
Sequence
MediaTimestamp
PayloadLength
PCM Payload
```

用途：

- 协议版本协商。
- 隔离不同会话。
- 检测丢包和乱序。
- 统计媒体时间。
- 丢弃旧会话或无关来源的数据。

完整数据报控制在 1400 字节以内。

### 12.3 抖动与积压

- 目标接收缓冲约 40～60 ms。
- 最大缓冲不超过 100～120 ms。
- 太迟到达的包直接丢弃。
- 队列积压时丢旧包，避免延迟无限增长。
- 缺少数据时输出静音，不重复播放旧样本。
- 音频包不重传。

界面可显示网络 RTT、丢包率和缓冲区深度。两台机器时钟未同步时，不把媒体时间戳用于声称精确的单向端到端延迟。

## 13. 界面设计

### 13.1 附近设备

显示设备名称、IP、在线状态和能力，提供：

- 使用它的麦克风。
- 刷新。
- 手动 IP 连接。

### 13.2 正在使用

显示：

```text
远端设备麦克风
→ 本机 BlackHole / VB-CABLE / 扬声器
```

同时显示电平、连接时长、RTT、丢包、缓冲状态、实时传输速率和累计传输数据量，提供断开按钮。增益范围为 −24～+24 dB，默认 0 dB，负值衰减、正值增益。

### 13.3 正在共享

显示：

```text
本机输入设备
→ 远端设备
```

同时显示会话状态、时长、网络统计、实时传输速率和累计传输数据量，提供停止共享按钮。增益与静音调节仅放在接收端（“正在使用”）。

### 13.4 授权弹窗

必须包含：

- 请求方名称。
- 使用哪台机器的麦克风。
- 音频发送方向。
- 接收用途。
- 允许和拒绝。

### 13.5 设置与设备检查

- 本机显示名称。
- 输入和输出设备。
- 网络接口和端口。
- 自动重连。
- 物理麦克风、BlackHole、VB-CABLE 和权限状态。
- 官方安装链接和重新检测。

后续版本可增加 Mixline 式拖拽画布、多路混音和每条连线独立音量。

## 14. 并发与资源生命周期

执行单元：

```text
UI 主线程
Controller goroutine
Discovery goroutine
TCP control goroutine
UDP sender / receiver goroutine
音频采集回调
音频输出回调
```

约束：

- 音频回调不做 UI 更新、日志输出或阻塞网络操作。
- 回调只复制必要数据并写入有界队列。
- UI 电平按约 10～15 Hz 更新，不按音频包频率刷新。
- 每个会话通过 `context.Context` 统一取消。
- 退出时停止采集、UDP、TCP 和输出设备。
- 角色切换、断开、失败和应用退出复用同一清理逻辑。
- 使用 MyGo 单实例锁，防止多个实例争用音频设备和端口。
- 同时双向使用并监听扬声器时提示回声风险，建议使用耳机或虚拟设备输出。

## 15. 建议代码结构

```text
desktop/
├── go.mod
├── DESIGN.md
├── cmd/
│   └── miclink/
│       └── main.go
└── internal/
    ├── app/
    │   ├── controller.go
    │   └── state.go
    ├── ui/
    ├── audio/
    │   ├── format.go
    │   ├── source.go
    │   ├── sink.go
    │   ├── graph.go
    │   └── malgo.go
    ├── discovery/
    │   └── mdns.go
    ├── session/
    │   ├── manager.go
    │   └── state.go
    ├── transport/
    │   ├── control.go
    │   └── udp.go
    ├── protocol/
    │   ├── messages.go
    │   └── packet.go
    └── config/
        └── store.go
```

## 16. 构建与发布

开发依赖：

- Go 1.27 以上。
- 固定版本的 MyGo。
- malgo。
- Windows MinGW 或 macOS Xcode Command Line Tools。
- macOS 接收虚拟麦克风模式需要用户自行安装 BlackHole。
- Windows 接收虚拟麦克风模式需要用户自行安装 VB-CABLE。

MyGo 负责生成：

- Windows 可执行文件和安装包。
- macOS `.app` 和 DMG。

发布还需处理：

- Windows 防火墙入站/出站许可。
- macOS 传入连接和麦克风权限。
- macOS 签名与公证。
- Windows 代码签名。
- 应用日志和崩溃日志目录。

## 17. 实施顺序

### 阶段 0：关键技术验证

只实现最小原型，验证：

1. MyGo Native UI 在 Windows 和 macOS 构建。
2. 带 malgo 的 CGO 应用可以打包运行。
3. Windows `malgo.Shared` 采集不妨碍 TeamSpeak / Zoom。
4. macOS 可以指定 BlackHole 输出。
5. Windows 安装 VB-CABLE 后，可以写入 CABLE Input，并由录音软件从 CABLE Output 收到测试音频。
6. Typeless 可以从对应虚拟输入收到语音。

阶段 0 通过后再开始正式应用。

### 阶段 1：统一音频与手动连接

- 音频源、音频目标和图模型。
- 手动 IP。
- PCM 包头、UDP 发送接收和有界抖动缓冲。
- Windows → Mac 完整链路。
- 开始、停止和反复切换的清理。

### 阶段 2：发现、授权和对称会话

- mDNS 设备列表。
- TCP 配对协议。
- 双向发起、允许、拒绝、超时和忙碌。
- 一条出站和一条入站会话。
- 心跳、断线和恢复。

### 阶段 3：界面完善

- 音频设备选择。
- 电平和网络统计。
- 配置持久化。
- 权限和虚拟声卡向导。
- 通知、托盘和自动重连。

### 阶段 4：发布与安全增强

- 安装包、签名和公证。
- 完整防火墙和权限指引。
- 根据分发范围增加可信设备、TLS 和音频加密。
- 后续再实现拖拽画布、多路混音和应用音频。

## 18. 验收矩阵

### 音频方向

- Windows 麦克风 → Mac BlackHole → Typeless。
- Mac 麦克风 → Windows VB-CABLE → Typeless / Zoom。
- Windows → Windows VB-CABLE。
- Mac → Mac BlackHole。
- 任意方向仅扬声器试听。

### 授权和状态

- 双向发起均能正确显示音频方向。
- 拒绝、超时、忙碌时不启动采集或发送。
- 未安装虚拟声卡时提供链接和重新检测，不崩溃。
- 对端输出打开失败时，发送端不启动采集。
- 网络中断、恢复和设备休眠有明确状态。

### 音频与系统

- TeamSpeak / Zoom 与发送端同时使用 Windows 物理麦克风。
- 48 kHz / 16-bit / mono 格式正确。
- UDP 包不超过 1400 字节。
- 正常局域网延迟小于 200 ms。
- 反复开始、停止和双向切换无残留音频设备、进程或 goroutine。
- 旧版与新版源码共存，端口冲突时给出可理解的提示。

## 19. 安全边界

首个可用版采用“可信局域网 + 用户逐次授权 + 随机会话 ID”：

- 未经同意不采集、不发送。
- 接收端只接受当前会话和已协商地址的数据。
- 用户停止后不自动重启麦克风。

此阶段音频仍是明文 PCM，能防止误连接，不能防御局域网内主动窃听或设备伪装。面向不受控网络分发前，应增加设备指纹、可信公钥、TLS 控制通道和 AES-GCM 或 DTLS 音频保护。

## 20. 参考资料

- MyGo：https://github.com/egoist/mygo
- MyGo Audio Capture：https://github.com/egoist/mygo/blob/main/docs/plugins/audiocapture.md
- MyGo Audio：https://github.com/egoist/mygo/blob/main/docs/audio.md
- MyGo 构建与分发：https://github.com/egoist/mygo/blob/main/docs/distribution.md
- malgo：https://github.com/gen2brain/malgo
- miniaudio：https://github.com/mackron/miniaudio
- grandcat/zeroconf：https://github.com/grandcat/zeroconf
- BlackHole：https://github.com/ExistentialAudio/BlackHole
- VB-CABLE：https://vb-audio.com/Cable/
- Logitech MIXLINE 设置：https://support.logi.com/hc/en-us/articles/24927037937303-How-do-I-set-up-my-audio-in-MIXLINE

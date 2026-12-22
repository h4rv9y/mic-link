<p align="center">
  <img alt="MicLink" src="resources/icon.png" width="96" />
</p>

<h1 align="center">MicLink</h1>

<p align="center">
  <strong>在局域网内的 Windows 与 macOS 之间低延迟共享麦克风。</strong>
</p>

<p align="center">
  <a href="README.md">English</a> · <strong>简体中文</strong>
</p>

<p align="center">
  <a href="LICENSE"><img alt="License: MIT" src="https://img.shields.io/badge/License-MIT-blue.svg" /></a>
</p>

---

**MicLink** 是一款使用 Go 构建的跨平台原生桌面应用，可将同一局域网内的任意 Windows 或 macOS 电脑变成另一台电脑的无线麦克风。接收端可以将远端麦克风路由到虚拟声卡（macOS 使用 **BlackHole**，Windows 使用 **VB-CABLE**），供 Zoom、Discord、OBS、语音输入法等第三方应用直接作为系统麦克风使用；也可以直接通过本机扬声器或耳机实时试听。

## 核心特性

- **对等双向架构** — 不区分发送端与接收端软件。每台设备既可以使用对方的麦克风，也可以把本机麦克风分享给对方，并支持同时维持一条入站会话和一条出站会话。
- **显式授权与隐私保护** — 未经对端明确同意前不会启动麦克风采集或发送音频。授权弹窗清晰展示请求方名称、IP、音频流向与接收用途，支持 30 秒超时与任一端随时停止。
- **局域网自动发现 + 手动 IP** — 通过 mDNS（`_miclink._tcp.local.`）自动发现附近设备；在多播受限的网络环境下支持手动输入 IPv4 地址（`IP` 或 `IP:端口`）直连探测。
- **低延迟音频管线** — 采用 `48 kHz / 16-bit / mono` 无压缩 PCM（每帧 `10 ms`）通过 UDP 传输，内置自适应有界抖动缓冲（目标 `50–110 ms`，上限 `160 ms`）及欠载平滑淡入淡出，避免爆音与延迟累积。
- **原生平台音频引擎** — macOS 采用原生 **CoreAudio** 后端，Windows 采用 `malgo` / `miniaudio` 的 **WASAPI 共享模式（Shared Mode）**，采集时不会独占设备，可与 TeamSpeak、Zoom、游戏等同时使用同一物理麦克风。
- **专业声卡单声道智能混音** — 针对双通道 USB 音频接口（如 Focusrite Scarlett、Steinberg UR22C 等仅单侧接入麦克风的场景）自动检测活跃声道，避免常规下混带来的 `-6 dB` 电平衰减。
- **实时监控与接收端调节** — 提供 32 段实时电平表、网络 RTT、丢包率、缓冲深度、实时传输速率与累计流量统计，并在接收端支持静音与 `-24 dB ~ +24 dB` 增益调节。
- **内置设备诊断与断线恢复** — 自动检测物理麦克风、系统麦克风权限以及 BlackHole / VB-CABLE 虚拟回路状态（绝不擅自安装驱动或修改系统默认音频设备）；支持 TCP 心跳保活、系统休眠唤醒处理以及网络短暂中断后的自动重连。

## 支持的使用组合

| 麦克风所在机器 | 接收并使用的机器 | 接收端虚拟声卡 |
| --- | --- | --- |
| Windows | macOS | [BlackHole](https://github.com/ExistentialAudio/BlackHole) |
| macOS | Windows | [VB-CABLE](https://vb-audio.com/Cable/) |
| Windows | Windows | [VB-CABLE](https://vb-audio.com/Cable/) |
| macOS | macOS | [BlackHole](https://github.com/ExistentialAudio/BlackHole) |
| 任意平台 | 任意平台（仅扬声器试听） | *无需安装* |

## 快速开始

### 环境要求

- **Go** `1.27.3` 及以上（[MyGo](https://github.com/egoist/mygo) 框架要求）
- **CGo 编译工具链**：
  - **macOS**：Xcode Command Line Tools（`xcode-select --install`）
  - **Windows**：已加入 `PATH` 的 MinGW-w64（GCC）
- **虚拟声卡驱动** *（仅在接收端使用“作为虚拟麦克风”模式时需要）*：
  - **macOS**：安装 [BlackHole 2ch](https://github.com/ExistentialAudio/BlackHole)（如 `brew install blackhole-2ch`）
  - **Windows**：安装 [VB-CABLE](https://vb-audio.com/Cable/)

### 构建与运行

```bash
# 克隆仓库
git clone https://github.com/h4rv9y/mic-link.git
cd mic-link

# 直接运行
go run ./cmd/miclink

# 或构建可执行文件
go build -o miclink ./cmd/miclink
```

> **macOS 提示：** 通过 `go run` 未打包运行时，由于缺少 `.app` 包的 `Info.plist`，macOS 无法弹出独立的麦克风权限申请框，此时会继承宿主终端的麦克风权限。

### 运行测试

```bash
go test ./...
```

## 使用方法

1. 在处于同一局域网的两台电脑上分别启动 **MicLink**。
2. 在 **附近设备** 列表中点击目标电脑（或点击 **手动输入 IP** 填写 `<IP>` / `<IP>:<端口>`）。
3. 选择音频方向：
   - **使用它的麦克风**：选择输出到 **虚拟麦克风**（`BlackHole` / `VB-CABLE`）或 **本机扬声器**。
   - **分享本机麦克风**：选择要分享的本机输入设备。
4. 在对端弹窗中点击同意后，音频通道即刻建立并开始实时传输。
5. 在第三方应用中选择虚拟麦克风作为输入设备：
   - **macOS**：在 Zoom、Discord、Typeless 等软件中选择 `BlackHole 2ch`。
   - **Windows**：在录音或会议软件中选择 `CABLE Output (VB-Audio Virtual Cable)`。

## 配置与端口

MicLink 会将配置以 JSON 格式保存在操作系统的用户配置目录中：

- **macOS**：`~/Library/Application Support/MicLink/config.json`
- **Windows**：`%AppData%\MicLink\config.json`

### 默认网络端口

| 服务 | 协议与端口 | 用途 |
| --- | --- | --- |
| 控制通道 | `TCP 5001` | 设备探测、授权握手、启动/停止指令、心跳检测 |
| 音频流 | `UDP 5000` | 48 kHz / 16-bit / mono 实时 PCM 音频帧（单包 `≤ 1400` 字节） |
| 局域网发现 | `UDP 5353` | mDNS / DNS-SD 服务广播与发现（`_miclink._tcp.local.`） |

请确保系统防火墙允许上述端口在局域网内通信。

### 环境变量覆盖

支持通过环境变量覆盖运行时配置（适合自定义端口或本机多实例调试）：

| 环境变量 | 说明 |
| --- | --- |
| `MICLINK_CONFIG` | 自定义 `config.json` 路径 |
| `MICLINK_DEVICE_ID` | 覆盖持久化设备 ID |
| `MICLINK_NAME` | 覆盖本机显示名称 |
| `MICLINK_CONTROL_PORT` | 覆盖 TCP 控制端口（默认 `5001`） |
| `MICLINK_AUDIO_PORT` | 覆盖 UDP 音频端口（默认 `5000`） |
| `MICLINK_ALLOW_MULTI` | 设为 `1` 可跳过单实例锁，允许同机多开调试 |

## 架构概览

```text
MyGo Native UI (internal/app)
       │
       ▼
Session Manager (internal/session)
 ├── Discovery (internal/discovery)      — mDNS 服务注册、设备浏览与离线清理
 ├── Control & UDP (internal/transport)  — TCP JSON 控制通道与 UDP 音频收发
 ├── Protocol (internal/protocol)        — 控制消息定义与 26 字节 UDP 音频包编解码
 └── Audio Engine (internal/audio)       — CoreAudio (macOS) / malgo (Windows)、
                                           自适应抖动缓冲、智能立体声下混与音频路由
```

### 目录结构

```text
.
├── cmd/miclink/          # 应用入口、单实例锁与窗口生命周期管理
├── internal/
│   ├── app/              # MyGo 原生界面、弹窗、主题、图标与状态绑定
│   ├── audio/            # CoreAudio / malgo 后端、抖动缓冲、音频处理与设备诊断
│   ├── config/           # JSON 配置读写与环境变量覆盖
│   ├── discovery/        # mDNS 广播与局域网设备发现
│   ├── protocol/         # TCP 控制协议消息与 UDP 音频帧封包
│   ├── session/          # 入站/出站会话状态机与断线重连
│   └── transport/        # TCP 控制服务端/客户端与 UDP 收发传输层
├── resources/            # 应用图标资源
├── licenses/             # 第三方开源许可说明
├── LICENSE               # 项目 MIT 开源协议
└── DESIGN.md             # 详细技术与实现设计文档
```

## 安全边界说明

MicLink 面向**可信局域网**场景设计：

- 每次建立音频共享前均需对端显式授权。
- 接收端仅处理与当前会话 ID 及已协商对端地址匹配的 UDP 数据包。
- 用户手动停止共享后，绝不会在后台自动重启麦克风。
- **注意：** 当前版本的控制消息与 PCM 音频流均在局域网内明文传输，请勿将相关端口直接暴露到不受信任的公共网络。

## 致谢

- [MyGo](https://github.com/egoist/mygo) — Go 原生桌面 UI 框架
- [malgo](https://github.com/gen2brain/malgo) & [miniaudio](https://github.com/mackron/miniaudio) — 跨平台音频采集与播放库
- [zeroconf](https://github.com/grandcat/zeroconf) — 纯 Go 实现的 mDNS / DNS-SD 服务发现库
- [Lucide Icons](https://github.com/lucide-icons/lucide) — 界面图标集（许可见 [licenses/Lucide.txt](licenses/Lucide.txt)）
- [BlackHole](https://github.com/ExistentialAudio/BlackHole) & [VB-CABLE](https://vb-audio.com/Cable/) — 虚拟环回声卡驱动

## 开源协议

本项目基于 [MIT License](LICENSE) 开源发布。第三方图标许可声明见 [licenses/Lucide.txt](licenses/Lucide.txt)。

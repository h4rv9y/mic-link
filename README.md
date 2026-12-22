<p align="center">
  <img alt="MicLink" src="resources/icon.png" width="96" />
</p>

<h1 align="center">MicLink</h1>

<p align="center">
  <strong>Share microphones across Windows and macOS over your local network with low latency.</strong>
</p>

<p align="center">
  <strong>English</strong> · <a href="README.zh-CN.md">简体中文</a>
</p>

<p align="center">
  <a href="LICENSE"><img alt="License: MIT" src="https://img.shields.io/badge/License-MIT-blue.svg" /></a>
</p>

---

**MicLink** is a native desktop application built with Go that turns any Windows or macOS computer on your LAN into a wireless microphone for another computer. Route a remote microphone into a virtual audio device (**BlackHole** on macOS / **VB-CABLE** on Windows) so apps like Zoom, Discord, OBS, or voice dictation tools can use it as a standard input—or monitor it directly through your speakers or headphones.

## Features

- **Symmetric Peer-to-Peer Design** — No separate sender/receiver apps. Any machine can request a remote microphone, share its own microphone, or maintain one inbound and one outbound session simultaneously.
- **Explicit Consent & Privacy** — Audio capture and streaming never start until the remote user explicitly approves the request. The authorization dialog displays the peer name, IP, audio direction, and destination, with a 30-second timeout and instant stop from either side.
- **Zero-Config LAN Discovery + Manual IP** — Automatically discovers nearby MicLink devices over mDNS (`_miclink._tcp.local.`), with fallback manual IPv4 (`IP` or `IP:port`) probing when multicast is unavailable.
- **Low-Latency Audio Pipeline** — Streams uncompressed `48 kHz / 16-bit / mono` PCM in `10 ms` frames over UDP with an adaptive bounded jitter buffer (`50–110 ms` target, `160 ms` hard cap) and smooth underrun fading to eliminate clicks.
- **Platform-Native Audio Backends** — Uses native **CoreAudio** on macOS and **WASAPI Shared Mode** (via `malgo`/`miniaudio`) on Windows so other apps (TeamSpeak, Zoom, games) can use the same physical microphone concurrently.
- **Smart Stereo Interface Handling** — Automatically detects single-channel microphones plugged into one side of a 2-channel USB audio interface (e.g., Focusrite Scarlett, Steinberg UR22C) and avoids the usual `-6 dB` mono downmix drop.
- **Live Telemetry & Receiver Controls** — Real-time 32-bar level meter, RTT, packet loss, jitter buffer depth, transfer rate, cumulative data counter, plus receiver-side mute and gain adjustment (`-24 dB` to `+24 dB`).
- **Built-In Diagnostics & Resilience** — Checks physical microphones, OS microphone permissions, and BlackHole/VB-CABLE loopback readiness (without auto-installing drivers or changing system defaults). Supports TCP heartbeats, sleep/wake handling, and optional auto-reconnect after brief network drops.

## Supported Combinations

| Microphone Host | Receiving Machine | Virtual Microphone Driver |
| --- | --- | --- |
| Windows | macOS | [BlackHole](https://github.com/ExistentialAudio/BlackHole) |
| macOS | Windows | [VB-CABLE](https://vb-audio.com/Cable/) |
| Windows | Windows | [VB-CABLE](https://vb-audio.com/Cable/) |
| macOS | macOS | [BlackHole](https://github.com/ExistentialAudio/BlackHole) |
| Any | Any (Speaker Monitoring) | *None required* |

## Quick Start

### Prerequisites

- **Go** `1.27.3` or later (required by [MyGo](https://github.com/egoist/mygo))
- **CGo Toolchain**:
  - **macOS**: Xcode Command Line Tools (`xcode-select --install`)
  - **Windows**: MinGW-w64 (GCC) in `PATH`
- **Virtual Audio Driver** *(only needed on the receiving machine when using Virtual Microphone mode)*:
  - **macOS**: Install [BlackHole 2ch](https://github.com/ExistentialAudio/BlackHole) (e.g. `brew install blackhole-2ch`)
  - **Windows**: Install [VB-CABLE](https://vb-audio.com/Cable/)

### Build & Run

```bash
# Clone the repository
git clone https://github.com/h4rv9y/mic-link.git
cd mic-link

# Run directly
go run ./cmd/miclink

# Or build a standalone binary
go build -o miclink ./cmd/miclink
```

> **macOS note:** When running unpackaged via `go run`, macOS cannot present an app-specific microphone permission prompt because there is no `.app` bundle `Info.plist`. MicLink will inherit the microphone permission of your terminal app.

### Run Tests

```bash
go test ./...
```

## How to Use

1. **Launch MicLink** on both computers connected to the same local network.
2. **Select a peer** from the **Nearby Devices** list (or click **Manual IP** to enter `<IP>` or `<IP>:<port>`).
3. **Choose the direction**:
   - **Use remote microphone** — Select either **Virtual Microphone** (`BlackHole` / `VB-CABLE`) or **Local Speakers**.
   - **Share local microphone** — Pick which local input device to send.
4. **Approve on the peer** — Once accepted, audio starts streaming immediately.
5. **Select the virtual mic in your target app**:
   - **macOS**: Choose `BlackHole 2ch` as the microphone input in Zoom, Discord, Typeless, etc.
   - **Windows**: Choose `CABLE Output (VB-Audio Virtual Cable)` as the recording input.

## Configuration & Ports

MicLink stores its settings in JSON at the OS user config directory:

- **macOS**: `~/Library/Application Support/MicLink/config.json`
- **Windows**: `%AppData%\MicLink\config.json`

### Default Network Ports

| Service | Protocol & Port | Purpose |
| --- | --- | --- |
| Control Channel | `TCP 5001` | Device probing, authorization handshake, start/stop, heartbeats |
| Audio Stream | `UDP 5000` | Real-time 48 kHz / 16-bit / mono PCM frames (`≤ 1400` bytes) |
| LAN Discovery | `UDP 5353` | mDNS / DNS-SD (`_miclink._tcp.local.`) |

Make sure your OS firewall permits local network traffic on these ports.

### Environment Variables

All runtime overrides are optional and useful for custom deployments or local multi-instance testing:

| Variable | Description |
| --- | --- |
| `MICLINK_CONFIG` | Custom path to `config.json` |
| `MICLINK_DEVICE_ID` | Override persistent device ID |
| `MICLINK_NAME` | Override displayed device name |
| `MICLINK_CONTROL_PORT` | Override TCP control port (default `5001`) |
| `MICLINK_AUDIO_PORT` | Override UDP audio port (default `5000`) |
| `MICLINK_ALLOW_MULTI` | Set to `1` to disable the single-instance lock |

## Architecture

```text
MyGo Native UI (internal/app)
       │
       ▼
Session Manager (internal/session)
 ├── Discovery (internal/discovery)      — mDNS advertise, browse & TTL pruning
 ├── Control & UDP (internal/transport)  — TCP JSON signaling & UDP audio sockets
 ├── Protocol (internal/protocol)        — Control messages & 26-byte UDP frame codec
 └── Audio Engine (internal/audio)       — CoreAudio (macOS) / malgo (Windows),
                                           adaptive jitter buffer, smart stereo mix & routing
```

### Project Layout

```text
.
├── cmd/miclink/          # Application entrypoint, single-instance lock & window lifecycle
├── internal/
│   ├── app/              # MyGo Native UI pages, dialogs, theme, icons & state bindings
│   ├── audio/            # CoreAudio / malgo backends, jitter buffer, DSP & diagnostics
│   ├── config/           # JSON config persistence and environment overrides
│   ├── discovery/        # mDNS service registration & LAN peer discovery
│   ├── protocol/         # TCP control message definitions & UDP audio packet framing
│   ├── session/          # Inbound/outbound session state machine & auto-reconnect
│   └── transport/        # TCP control listener/client & UDP sender/receiver
├── resources/            # App icon assets
├── licenses/             # Third-party license notices
├── LICENSE               # Project MIT license
└── DESIGN.md             # Technical design document (Chinese)
```

## Security & Trust Model

MicLink is designed for **trusted local networks**:

- Capture and transmission require explicit per-session approval from the peer.
- Incoming UDP packets are filtered by the active session ID and negotiated peer address.
- Stopping a session never automatically restarts the microphone.
- **Note:** Audio frames and control messages are currently sent unencrypted over LAN. Do not expose MicLink ports to untrusted or public networks.

## Acknowledgments

- [MyGo](https://github.com/egoist/mygo) — Native Go desktop UI framework
- [malgo](https://github.com/gen2brain/malgo) & [miniaudio](https://github.com/mackron/miniaudio) — Cross-platform audio capture and playback
- [zeroconf](https://github.com/grandcat/zeroconf) — Pure-Go mDNS / DNS-SD discovery
- [Lucide Icons](https://github.com/lucide-icons/lucide) — UI iconography (see [licenses/Lucide.txt](licenses/Lucide.txt))
- [BlackHole](https://github.com/ExistentialAudio/BlackHole) & [VB-CABLE](https://vb-audio.com/Cable/) — Virtual loopback audio drivers

## License

This project is licensed under the [MIT License](LICENSE). Third-party icon notices are included in [licenses/Lucide.txt](licenses/Lucide.txt).

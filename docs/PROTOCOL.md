# PROTOCOL: Thumbwave (Draft v0)

Status: Draft 0.2 · December 2026 · Protocol version: 0
Related documents: `ARCHITECTURE.md`, `ROADMAP.md`

This document is the **wire contract** between the Android client (Kotlin), Linux host (Go), and any future clients. Values marked *(proposed)* may be refined during Phase 0. Any change to this contract must update the shared test vectors in `protocol/testdata/`.

## 1. Overview

Two channels per session:

| Channel | Transport | Purpose | Reliability |
|---|---|---|---|
| Control | TCP | Pairing, capabilities, slot assignment, mode, profiles, `StopAll` | Reliable, ordered |
| Data | UDP | Input state, motion, rumble, lightbar, ping/pong | Unreliable, unordered |

Default ports *(proposed)*: TCP control `47800`, UDP data `47801`.

All multi-byte integers use **little-endian** byte order.

### 1.1 LAN Discovery (mDNS) *(proposed)*

- Service type: `_thumbwave._tcp` on the TCP control port.
- TXT records: `v=0`, `name=<host display name>`, `pk=<first 8 bytes of host static public key, base64url>` (fingerprint only; full public key comes from QR/manual pairing).

## 2. Pairing and Encryption

### 2.1 QR / Pairing URI

```text
thumbwave://pair?v=0&host=<ip:port>&pk=<host_static_pk_base64url>&tok=<one_time_token>&name=<url_encoded_host_name>
```

- `tok` is short-lived *(proposed: 120 seconds)* and single-use.
- `host` may contain a comma-separated list of candidate `ip:port` addresses (e.g., if the host has multiple active LAN interfaces); the client tries them in order.
- The app must provide manual code entry as a fallback for devices without QR scanning.

### 2.2 Handshake and Key Derivation

*(proposed)* Noise `Noise_IK_25519_ChaChaPoly_SHA256` over the TCP control channel. The client already knows the host's static public key from the QR code and sends its own static public key encrypted in message 1.

- **TCP Noise framing:** During and after the handshake, each Noise message is prefixed with a 2-byte **unsigned big-endian** (or little-endian — finalize in Phase 0; standard Noise convention is 2-byte big-endian) length of the Noise message (max 65535 bytes, including the 16-byte Poly1305 tag).
- **First-time pairing:** After the Noise handshake completes, the client sends `PairRequest` containing `tok` over the encrypted control channel. The host validates `tok`, stores the client's authenticated static public key as a trusted device, and replies with `PairResult`. (If an unpaired client sends any message other than `PairRequest`, the host rejects with `not_paired` and closes the connection.)
- **Reconnection:** The host recognizes the client's authenticated static public key from the Noise handshake; `PairRequest` is skipped and the client proceeds directly to `ClientHello`.
- **UDP session key derivation:** Derived from the **secret transport key material** produced by the Noise handshake (e.g., using `HKDF-SHA256(ikm = noise_split_secret, salt = handshake_hash, info = label)` — **never** from the public `handshake_hash` alone). Two distinct 32-byte keys are derived:
  - `k_c2h` with label `thumbwave-udp-c2h-v0` (client → host)
  - `k_h2c` with label `thumbwave-udp-h2c-v0` (host → client)

**[VERIFY]** `Noise_IK_25519_ChaChaPoly_SHA256` interoperability between `flynn/noise` and `java-noise` (or chosen Kotlin library) using fixed test vectors.

## 3. Data Channel (UDP)

### 3.1 Datagram Format

| Offset | Size | Field | Description |
|---|---|---|---|
| 0 | 2 | `magic` | `0x54 0x57` ("TW") |
| 2 | 1 | `version` | `0` |
| 3 | 1 | `type` | Message type (see Section 3.2) |
| 4 | 4 | `session_id` | Assigned in `SlotAssigned` |
| 8 | 8 | `counter` | Monotonically increasing per-direction packet counter (starts at 0) |
| 16 | N | `ciphertext` | Encrypted payload |
| 16+N | 16 | `tag` | Poly1305 authentication tag |

- **AEAD cipher:** RFC 8439 `ChaCha20-Poly1305` using `k_c2h` or `k_h2c` depending on direction.
- **12-byte nonce:** 4 zero bytes (`0x00 0x00 0x00 0x00`) followed by the 8-byte little-endian `counter`.
- **Associated Data (AAD):** The 16-byte plaintext header (offsets 0..15).
- **Anti-replay window:** Receivers maintain a sliding anti-replay window *(proposed: 128 packets)* per direction and drop duplicate or expired packets.
- **MTU safety:** Keep total datagram size below a safe MTU *(proposed: ≤ 512 bytes)*.
- **Return address learning:** The host learns (and updates on Wi-Fi roaming) the client's UDP `ip:port` from the most recent **authenticated** UDP datagram matching `session_id`. Immediately after receiving `SlotAssigned`, the client sends an initial UDP `PING` so the host can bind its return address.

### 3.2 Message Types

| Type | Name | Direction |
|---|---|---|
| 0x01 | `INPUT_STATE` | client → host |
| 0x02 | `MOTION` | client → host |
| 0x03 | `TOUCHPAD` | client → host (P2) |
| 0x10 | `RUMBLE` | host → client |
| 0x11 | `LIGHTBAR` | host → client (P2) |
| 0x12 | `TRIGGER_FX` | host → client (P2, reserved) |
| 0x20 | `PING` | bidirectional |
| 0x21 | `PONG` | bidirectional |

Unknown message types are silently ignored (not treated as errors).

### 3.3 `INPUT_STATE` (0x01) — 16 bytes

| Field | Type | Description |
|---|---|---|
| `seq` | u16 | Increments per state packet (wrapping). Host applies only the newest (modular comparison) |
| `buttons` | u32 | Bitmask (see Section 3.7) |
| `lx`, `ly`, `rx`, `ry` | i16 | -32768 to 32767, 0 = center. **Axis convention:** X negative = left, positive = right; Y negative = up, positive = down (matches Linux `evdev`) |
| `lt`, `rt` | u8 | 0 to 255 (0 = released, 255 = fully pressed) |

The client sends the **full** state periodically *(proposed: 60–120 Hz)* and **immediately** on any button state change.

### 3.4 `MOTION` (0x02) — 33 bytes

| Field | Type | Description |
|---|---|---|
| `ts_us` | u64 | Microseconds from client monotonic clock |
| `accel` | 3 × f32 | Linear acceleration (m/s²) |
| `gyro` | 3 × f32 | Angular velocity (rad/s) |
| `rotation` | u8 | Screen rotation: 0, 1, 2, 3 (multiples of 90°) |

Axes follow the Android sensor coordinate system. Axis remapping to backend conventions (DSU or DualSense) is performed on the host and **must be tested per emulator**. Receivers must drop `MOTION` packets with a `counter` lower than the last applied `MOTION` packet to avoid backward-in-time jitter.

### 3.5 `RUMBLE` (0x10) — 11 bytes

| Field | Type | Description |
|---|---|---|
| `effect_id` | u16 | Effect ID from the game/kernel |
| `op` | u8 | `1` = play, `2` = stop, `3` = stop_all |
| `strong` | u16 | Low-frequency motor intensity (0..65535) |
| `weak` | u16 | High-frequency motor intensity (0..65535) |
| `duration_ms` | u16 | `0` = indefinite (still capped by client failsafe max duration) |
| `delay_ms` | u16 | Delay before starting |

**Out-of-order & loss protection:** The client must ignore any `RUMBLE` packet whose UDP `counter` is lower than the last applied `RUMBLE` packet (so a delayed `play` can never restart a stopped effect). For `stop` and `stop_all`, the host may retransmit once after ~20 ms or mirror `stop_all` over TCP (`0x09`).

### 3.6 `LIGHTBAR` (0x11) — 4 bytes

`r`, `g`, `b` (`u8`), `player_led` (`u8`). DualSense mode only.

### 3.7 Button Bitmask

| Bit | Button |
|---|---|
| 0 | A / Cross |
| 1 | B / Circle |
| 2 | X / Square |
| 3 | Y / Triangle |
| 4 | LB / L1 |
| 5 | RB / R1 |
| 6 | Back / Select |
| 7 | Start |
| 8 | Guide / Home |
| 9 | L3 |
| 10 | R3 |
| 11 | D-pad Up |
| 12 | D-pad Down |
| 13 | D-pad Left |
| 14 | D-pad Right |
| 15 | Touchpad Click |
| 16 | Share / Capture |
| 17–31 | Reserved (must be 0) |

### 3.8 `PING` (0x20) — 12 bytes / `PONG` (0x21) — 20 bytes

- `PING`: `token` (`u32`), `ts_us` (`u64`).
- `PONG`: echoes `token` (`u32`) and `ts_us` (`u64`), followed by `peer_ts_us` (`u64`).

Used for RTT measurement, UDP return-address binding, and liveness.

## 4. Control Channel (TCP)

### 4.1 Framing

Inside each decrypted Noise transport message:

```text
u8   msg_type
...  payload (Protobuf, proposed; schema in protocol/control.proto)
```

Because Noise transport frames already carry a 2-byte outer length prefix and are limited to 65535 bytes (max plaintext 65519 bytes after the 16-byte AEAD tag), each control message fits in a single Noise frame *(proposed max payload: 65000 bytes)*.

### 4.2 Control Messages

| Type | Name | Direction | Summary |
|---|---|---|---|
| 0x01 | `ClientHello` | C → H | Protocol version, device name, platform, capabilities (Section 4.3) |
| 0x02 | `ServerHello` | H → C | Protocol version, host name, supported modes, UDP port |
| 0x03 | `PairRequest` | C → H | One-time `tok` (first-time pairing only) |
| 0x04 | `PairResult` | H → C | Success/failure, reason |
| 0x05 | `SlotAssigned` | H → C | Slot index, active mode, UDP `session_id` |
| 0x06 | `SetMode` | C → H | Requested controller mode |
| 0x07 | `ModeChanged` | H → C | Active mode, or fallback reason |
| 0x08 | `ProfileSync` | bidirectional | Profile payload |
| 0x09 | `StopAll` | H → C | Immediately stop all vibration |
| 0x0A | `Disconnect` | bidirectional | Reason |
| 0x0B | `Error` | bidirectional | Error code and human-readable message |

### 4.3 Client Capabilities (`ClientHello`)

| Field | Description |
|---|---|
| `has_vibrator` | `bool` |
| `has_amplitude_control` | `bool` |
| `primitives` | Bitmask of supported haptic primitives (click, tick, thud, etc.) |
| `sensors` | Bitmask of available sensors (gyro, accelerometer) |
| `max_sensor_hz` | Maximum supported sensor sampling rate |
| `android_sdk` | Android API level |
| `battery_percent` | 0–100 (or 255 if unknown) |

### 4.4 Error Codes

| Code | Name | Meaning |
|---|---|---|
| 1 | `unsupported_version` | Incompatible major protocol version |
| 2 | `not_paired` | Client static key is not trusted |
| 3 | `token_invalid` | Pairing token expired or already consumed |
| 4 | `slot_unavailable` | No free player slot on host |
| 5 | `backend_unavailable` | Virtual device creation failed (includes root cause, e.g., permissions/module) |
| 6 | `internal` | Unexpected host or client error |

## 5. Timings and Failsafes

Values are *(proposed)* and must be validated in Phase 0:

| Parameter | Value |
|---|---|
| `INPUT_STATE` transmit rate | 60–120 Hz (plus immediate on button change) |
| Host `PING` interval | **5 Hz** (every 200 ms; allows 2 missed packets before failsafe) |
| Client vibration failsafe timeout | **500 ms** without any valid host message |
| Host client-disconnect timeout | **2 s** without any valid client packet |
| Max single rumble duration on client | Hard upper bound (e.g., 5 s), regardless of `duration_ms` |

## 6. Versioning and Compatibility

- Different major protocol version: reject with `unsupported_version`.
- Adding optional fields or new message types does not bump the major version.
- Receivers ignore unknown fields and unknown message types.

## 7. Shared Test Vectors

Stored in `protocol/testdata/`: JSON files containing logical payloads and expected encoded hex bytes (both plaintext and encrypted with fixed test keys). Required for `INPUT_STATE`, `MOTION`, `RUMBLE`, `PING`/`PONG`, and one complete Go ↔ Kotlin Noise handshake + UDP key derivation.

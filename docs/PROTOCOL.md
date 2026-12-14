# PROTOCOL: Thumbwave (Draft v0.3)

Status: Draft 0.3 · December 2026 · Protocol version: 0
Related documents: `ARCHITECTURE.md`, `ROADMAP.md`, `GLOSSARY.md`

This document is the **wire contract** between the Android client (Kotlin), Linux host (Go), and any future clients. Values marked *(proposed)* may be refined during Phase 0. Any change to this contract must update the shared test vectors in `protocol/testdata/`.

## 1. Overview

Two channels per session:

| Channel | Transport | Purpose | Reliability |
|---|---|---|---|
| Control | TCP | Pairing, capabilities, slot assignment, mode, motion config, profiles, `StopAll` | Reliable, ordered |
| Data | UDP | Input state, motion, rumble, lightbar, ping/pong | Unreliable, unordered |

Default ports *(proposed)*: TCP control `47800`, UDP data `47801`.

**Byte order:** All multi-byte integers and IEEE-754 `f32` floats use **little-endian** byte order, **except** the 2-byte outer TCP Noise frame length prefix, which uses **unsigned big-endian** (standard Noise/TCP convention).

### 1.1 LAN Discovery (mDNS) *(proposed)*

- Service type: `_thumbwave._tcp` on the TCP control port.
- TXT records: `v=0`, `name=<host display name>`, `pk=<first 8 bytes of host static public key, base64url>` (fingerprint only; full public key comes from QR/manual pairing).

## 2. Pairing and Encryption

### 2.1 QR / Pairing URI

```text
thumbwave://pair?v=0&host=<ip:port>&pk=<host_static_pk_base64url>&tok=<one_time_token>&name=<url_encoded_host_name>
```

- `tok` is at least 128-bit CSPRNG (base64url), short-lived *(proposed: 120 seconds)*, and single-use.
- `host` may contain a comma-separated list of candidate LAN `ip:port` addresses (IPv6 formatted per RFC 3986 `[addr]:port`; non-LAN virtual bridges like Docker excluded). Clients dial candidates in parallel (Happy Eyeballs) or with a ≤ 1 s per-candidate timeout.
- The app must provide manual pairing as a fallback (MVP: copy-paste the same compact `thumbwave://pair?...` pairing string as QR, preserving full `Noise_IK` security without a separate PAKE/SAS protocol; mDNS + 6-digit SAS may be considered in Phase 4).

### 2.2 Handshake and Key Derivation

*(proposed)* Noise `Noise_IK_25519_ChaChaPoly_SHA256` over the TCP control channel:

- **Prologue & handshake payloads:** Prologue is UTF-8 `"thumbwave-v0"` (no null terminator); handshake message payloads are empty (`0` bytes).
- **TCP Noise framing:** Every handshake and transport Noise message is prefixed with a **2-byte unsigned big-endian** length (max 65535 bytes, including the 16-byte Poly1305 tag).
- **Unpaired state protection:** Because `Noise_IK` completes before `PairRequest`, an unpaired connection is subject to a strict **5-second idle timeout**, **single-attempt-per-connection** rule (any invalid `PairRequest` or non-`PairRequest` message returns an error and immediately closes TCP), and per-IP/per-token rate limiting.
- **Reconnect key & counter lifecycle:** Every `Reconnecting -> Active` transition **must** open a new TCP connection, complete a fresh `Noise_IK` handshake, derive fresh UDP keys (`k_c2h`, `k_h2c`), assign a fresh non-zero 32-bit CSPRNG `session_id`, and start both UDP counters at `0`. Sessions must terminate before `counter` reaches `2^64 - 1`.
- **UDP session key derivation:** Two distinct 32-byte keys are derived via `HKDF-SHA256(ikm = udp_master_secret, salt = handshake_hash, info = UTF8(label))`:
  - `k_c2h` with label `"thumbwave-udp-c2h-v0"` (client → host)
  - `k_h2c` with label `"thumbwave-udp-h2c-v0"` (host → client)
  - **Source of `udp_master_secret`:** Host generates a fresh 32-byte CSPRNG secret per session and sends it inside Noise-encrypted `SlotAssigned` (locked in `T0.6` Go spike: `flynn/noise@v1.1.0` does not export `ck` or ASK, only `ChannelBinding()` which is the public `handshake_hash`). Never derive UDP keys solely from the public `handshake_hash`.

**[VERIFY]** `Noise_IK_25519_ChaChaPoly_SHA256` interoperability between `flynn/noise` and `java-noise` (or chosen Kotlin library) using fixed test vectors.

## 3. Data Channel (UDP)

### 3.1 Datagram Format & Verification Pipeline

| Offset | Size | Field | Description |
|---|---|---|---|
| 0 | 2 | `magic` | `0x54 0x57` ("TW") |
| 2 | 1 | `version` | `0` |
| 3 | 1 | `type` | Message type (see Section 3.2) |
| 4 | 4 | `session_id` | Non-zero 32-bit CSPRNG ID from `SlotAssigned` |
| 8 | 8 | `counter` | Monotonically increasing per-direction packet counter (starts at 0) |
| 16 | N | `ciphertext` | Encrypted payload |
| 16+N | 16 | `tag` | Poly1305 authentication tag |

- **AEAD cipher:** RFC 8439 `ChaCha20-Poly1305` using `k_c2h` or `k_h2c`.
- **12-byte nonce:** 4 zero bytes (`0x00 0x00 0x00 0x00`) followed by the 8-byte little-endian `counter`.
- **Associated Data (AAD):** The 16-byte plaintext header (offsets 0..15).
- **Mandatory 4-step receive pipeline:**
  1. Look up active session by `session_id`; check the sliding anti-replay window *(proposed: 128 packets)* **read-only** (drop if duplicate or older than window).
  2. Decrypt and verify the Poly1305 AEAD tag (drop silently on failure — **never** mutate window or return address before verification).
  3. Advance the anti-replay window.
  4. Validate decrypted payload length `N` matches the expected size for known message types (drop if mismatched), and (on host) update the client's UDP return `ip:port` to support NAT/Wi-Fi roaming.
- **MTU safety:** Keep total datagram size ≤ 512 bytes.
- **Return address binding:** After `SlotAssigned`, the client sends UDP `PING` every 100 ms until it receives `PONG` (and any valid `INPUT_STATE` also binds the host's return address).

### 3.2 Message Types

| Type | Name | Direction | Fixed Payload Size |
|---|---|---|---|
| 0x01 | `INPUT_STATE` | client → host | 16 bytes |
| 0x02 | `MOTION` | client → host | 33 bytes |
| 0x03 | `TOUCHPAD` | client → host (P2) | 10 bytes |
| 0x10 | `RUMBLE` | host → client | 13 bytes |
| 0x11 | `LIGHTBAR` | host → client (P2) | 4 bytes |
| 0x12 | `TRIGGER_FX` | host → client (P2, reserved) | TBD |
| 0x20 | `PING` | bidirectional | 12 bytes |
| 0x21 | `PONG` | bidirectional | 20 bytes |

Unknown message types are silently ignored (not treated as errors).

### 3.3 `INPUT_STATE` (0x01) — 16 bytes

| Field | Type | Description |
|---|---|---|
| `seq` | u16 | Increments per state packet (wrapping). Host applies only if `int16(new_seq - last_seq) > 0` |
| `buttons` | u32 | Bitmask (see Section 3.7) |
| `lx`, `ly`, `rx`, `ry` | i16 | -32768 to 32767, 0 = center. **Axis convention:** X negative = left, positive = right; Y negative = up, positive = down (matches Linux `evdev`) |
| `lt`, `rt` | u8 | 0 to 255 (0 = released, 255 = fully pressed) |

The client sends the **full** state periodically *(proposed: 60–120 Hz)* and **immediately** on any button state change.

### 3.4 `MOTION` (0x02) — 33 bytes

| Field | Type | Description |
|---|---|---|
| `ts_us` | u64 | Microseconds from client monotonic clock |
| `accel` | 3 × f32 | Linear acceleration `(x, y, z)` in m/s² (IEEE-754 binary32 LE) |
| `gyro` | 3 × f32 | Angular velocity `(x, y, z)` in rad/s (IEEE-754 binary32 LE) |
| `rotation` | u8 | Screen rotation: 0, 1, 2, 3 (multiples of 90°) |

Axes follow the Android sensor coordinate system; remapping to backend conventions (DSU/DualSense) is performed on the host and tested per emulator. Receivers must drop packets containing non-finite floats (`NaN`, `±Inf`) and drop `MOTION` packets whose UDP `counter` is lower than the last applied `MOTION` packet.

### 3.4a `TOUCHPAD` (0x03) — 10 bytes

Fixed 2-finger contact payload (`2 × 5` bytes, slot `0` then slot `1`):

| Field (per slot) | Type | Description |
|---|---|---|
| `flags_id` | u8 | Bit 7 (`0x80`) = `active` (`1` = touching, `0` = released); bits 0..6 (`0x7f`) = `tracking_id` (`0..127`) |
| `x` | u16 | Touchpad X coordinate (`0..1919`, LE) |
| `y` | u16 | Touchpad Y coordinate (`0..1079`, LE) |

- When `active == 0`, the sender **must** zero `tracking_id`, `x`, and `y`.
- Active contacts **must** preserve their slot index by `tracking_id`; any 3rd+ simultaneous finger **must** be ignored.
- Receivers **must** reject packets with `x > 1919` or `y > 1079`, reject inactive slots with non-zero `tracking_id`/`x`/`y`, and drop `TOUCHPAD` packets whose UDP `counter` is `<=` the last applied `TOUCHPAD` packet (unsigned wrap-safe, matching `MOTION`).

### 3.5 `RUMBLE` (0x10) — 13 bytes

| Field | Type | Description |
|---|---|---|
| `rumble_seq` | u16 | Monotonically increasing logical rumble command sequence (wrapping, `int16(new - last) > 0`). Retransmits of `stop`/`stop_all` reuse the **original** `rumble_seq` |
| `effect_id` | u16 | Effect ID from the game/kernel |
| `op` | u8 | `1` = play, `2` = stop, `3` = stop_all |
| `strong` | u16 | Low-frequency motor intensity (0..65535) |
| `weak` | u16 | High-frequency motor intensity (0..65535) |
| `duration_ms` | u16 | `0` = indefinite (capped by client failsafe max duration); kernel durations `> 65535 ms` are clamped to `65535` |
| `delay_ms` | u16 | Delay before motor engages |

**Client state & out-of-order rules:**
- Track `last_rumble_seq` **per `effect_id`** plus a separate `last_stop_all_seq` (shared with TCP `StopAll`).
- Drop a `RUMBLE` packet for `effect_id` if `int16(rumble_seq - last_rumble_seq[effect_id]) <= 0` or `int16(rumble_seq - last_stop_all_seq) <= 0`.
- `play` on an active `effect_id` replaces/restarts it; `strong=0, weak=0` acts as `stop`; `stop` cancels any pending `delay_ms` timer.
- Multiple active `effect_id`s mix via `max(strong)` / `max(weak)` on single-motor phones.
- The client's max-duration cap starts when the motor engages (after `delay_ms`).
- For `stop`/`stop_all`, the host may retransmit once after ~20 ms reusing the original `rumble_seq` (with a new UDP `counter`).

### 3.6 `LIGHTBAR` (0x11) — 4 bytes

`r`, `g`, `b` (`u8`), `player_led` (`u8`, DualSense 5-bit LED bitmask). DualSense mode only.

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

- `PING`: `token` (`u32`), `ts_us` (`u64`, sender monotonic clock).
- `PONG`: echoes `token` (`u32`) and `ts_us` (`u64`), followed by `peer_ts_us` (`u64`, responder monotonic clock).

Every valid `PING` must elicit a `PONG`. Both `PING` and `PONG` reset liveness watchdogs.

## 4. Control Channel (TCP)

### 4.1 Framing

Inside each decrypted Noise transport message (outer 2-byte BE length ≤ 65535):

```text
u8   msg_type
...  payload (UTF-8 JSON; Go encoding/json, Kotlin kotlinx.serialization)
```

Max plaintext payload *(proposed)*: 65000 bytes.

### 4.2 Control Sequences

**First-time pairing:**
```text
C -> H: Noise_IK Handshake
C -> H: PairRequest (protocol_version, tok)
H -> C: PairResult (ok)               [or Error(token_invalid / unsupported_version) + close]
C -> H: ClientHello (version, caps)
H -> C: ServerHello (version, modes, udp_port)
H -> C: SlotAssigned (slot_index, active_mode, session_id, [udp_master_secret])
C -> H: UDP PING (retry 100ms until PONG)
```

**Reconnection (trusted client):**
```text
C -> H: Noise_IK Handshake
C -> H: ClientHello (version, caps)   [if key was revoked, H replies Error(not_paired) + close]
H -> C: ServerHello + SlotAssigned    [supersedes any stale session for same client key, preserving slot]
C -> H: UDP PING (retry 100ms until PONG)
```

### 4.3 Control Messages

| Type | Name | Direction | Summary |
|---|---|---|---|
| 0x01 | `ClientHello` | C → H | Protocol version, device name, platform, capabilities (Section 4.4) |
| 0x02 | `ServerHello` | H → C | Protocol version, host name, supported modes, UDP port |
| 0x03 | `PairRequest` | C → H | Protocol version, one-time `tok` (first-time pairing only) |
| 0x04 | `PairResult` | H → C | Success/failure, reason |
| 0x05 | `SlotAssigned` | H → C | 0-based `slot_index`, active mode, UDP `session_id` |
| 0x06 | `SetMode` | C → H | Requested controller mode |
| 0x07 | `ModeChanged` | H → C | Active mode, `switching` flag, or fallback reason |
| 0x08 | `ProfileSync` | bidirectional | Profile payload |
| 0x09 | `StopAll` | H → C | `rumble_seq` (`u16`); immediately stop all vibration |
| 0x0A | `Disconnect` | bidirectional | Reason code and message |
| 0x0B | `Error` | bidirectional | Error code and human-readable message |
| 0x0C | `SetMotionConfig` | H → C | `enabled` (`bool`), `target_hz` (`u16`) |

### 4.4 Client Capabilities (`ClientHello`)

| Field | Description |
|---|---|
| `has_vibrator` | `bool` |
| `has_amplitude_control` | `bool` |
| `primitives` | Bitmask of supported haptic primitives (click, tick, thud, etc.) |
| `sensors` | Bitmask of available sensors (bit 0 = gyro, bit 1 = accel) |
| `max_sensor_hz` | Maximum supported sensor sampling rate |
| `android_sdk` | Android API level |
| `battery_percent` | 0–100 (or 255 if unknown) |

### 4.5 Error Codes

| Code | Name | Meaning |
|---|---|---|
| 1 | `unsupported_version` | Incompatible protocol version |
| 2 | `not_paired` | Client static key is not trusted (or was revoked; client clears paired state and prompts re-pair) |
| 3 | `token_invalid` | Pairing token expired or already consumed |
| 4 | `slot_unavailable` | No free player slot on host |
| 5 | `backend_unavailable` | Virtual device creation failed (includes root cause, e.g., permissions/module) |
| 6 | `internal` | Unexpected host or client error |

## 5. Timings and Failsafes

Values are *(proposed)* and must be validated in Phase 0:

| Parameter | Value |
|---|---|
| `INPUT_STATE` transmit rate | 60–120 Hz (plus immediate on button change) |
| Host UDP `PING` interval | **5 Hz** (every 200 ms; tolerates 2 missed packets before failsafe) |
| Client vibration failsafe timeout | **500 ms** without any valid host UDP message |
| Host client-disconnect timeout | **2 s** without any valid client packet |
| TCP control liveness | TCP keepalive enabled; dead TCP closes session even if UDP continues |
| Max single rumble duration on client | Hard upper bound (5 s), measured from motor engagement |

## 6. Versioning and Compatibility

- Different `version`: reject with `unsupported_version`.
- Adding optional fields or new message types does not bump `version`.
- Receivers ignore unknown fields and unknown message types.

## 7. Shared Test Vectors

Stored in `protocol/testdata/`: JSON files containing logical payloads and expected encoded hex bytes (both plaintext and encrypted with fixed test keys). Required for `INPUT_STATE`, `MOTION`, `RUMBLE`, `PING`/`PONG`, anti-replay window cases, and one complete Go ↔ Kotlin Noise handshake + UDP key derivation.

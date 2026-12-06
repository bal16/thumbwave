# Thumbwave Domain Glossary

Canonical terms used across all Thumbwave documentation and code. Keep this file free of implementation details.

- **Host:** The Linux PC running the Thumbwave daemon (`thumbwaved`) and virtual controller devices.
- **Client:** The mobile application (Android, or future web client) operated by a player to send controller inputs and receive feedback.
- **Trusted Client:** A client whose static public key has been authenticated and persisted by the host via pairing.
- **Player Slot:** A logical seat on the host (e.g., Player 1, Player 2) bound to at most one active virtual gamepad at a time.
- **Backend:** A host-side virtual controller implementation that translates neutral inputs into Linux kernel devices or emulator protocols (e.g., `Generic`, `DualSense`).
- **Motion Sidecar (DSU):** A host-side motion server (Cemuhook UDP) that consumes motion data alongside a gamepad backend without creating a second virtual gamepad.
- **Mode:** The user-facing controller configuration selected for a session or profile (e.g., Generic, Generic + DSU, DualSense).
- **Profile:** A saved set of mode, layout, haptic, and motion settings associated with a game or emulator.
- **UI Haptics:** Short tactile feedback triggered locally on the client when pressing on-screen controls, independent of the network.
- **Game Haptics (Rumble):** Vibration effects originated by a game or emulator on the host (via Linux Force Feedback or controller reports) and forwarded to the client.
- **Failsafe:** The client-side safety cutoff that immediately stops all vibration when host contact is lost or the app leaves the foreground.

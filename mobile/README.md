# OCD Manager mobile app

Expo / React Native companion for the local OCD desktop engine.

## Requirements

- Node.js 22.13 or newer
- Expo SDK 58
- Android Studio / Android SDK for Android builds
- Xcode 26.4 or newer for iOS builds

## Run

```sh
cd mobile
npm install
npx expo install --fix
npx expo start
```

For native development builds:

```sh
npx expo run:android
npx expo run:ios
```

## Local connection

Start OCD Manager on the computer and open **Settings** in the mobile app. Enter the computer's LAN address, such as `http://192.168.1.20:8090`. Keep both devices on the same trusted Wi-Fi network.

The mobile app does not use a cloud relay. The current screens connect to the desktop gallery, saved libraries, phone inbox workflow and quarantine restore API. On Android, choose an external folder in **Devices** to copy selected camera-roll items directly to a USB drive or another folder exposed by the Storage Access Framework. Direct copies and computer uploads are SHA-256 verified; originals on the phone are not deleted. On iPhone, the current path is a verified local-network backup to the computer; direct external-drive folder selection still needs a native iOS folder-picker module.

## Integration status

This is the native app foundation. Byte-range resumable transfers, duplicate-aware folder reconciliation on external drives, pinch-density controls, a full storage breakdown, and additional platform-specific file-provider testing are still being implemented. The upload queue persists selected assets and safely retries completed or interrupted file transfers; it currently restarts an interrupted individual file from the beginning. Do not treat the mobile app as a finished backup client yet.

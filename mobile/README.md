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

The mobile app does not use a cloud relay. The current screens connect to the desktop gallery, saved libraries, phone inbox workflow and quarantine restore API.

## Integration status

This is the native app foundation. Native camera-roll upload, resumable transfer queue, Android USB/SAF direct-drive support, richer media viewer, pinch-density controls, storage breakdown and full settings persistence are still being implemented. Do not treat the mobile app as a finished backup client yet.

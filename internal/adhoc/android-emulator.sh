#!/bin/bash
# Starts a headless Android emulator in an ad-hoc workspace and waits until it
# has booted. The image has the SDK but no emulator, and its SDK folder is
# root's. So the emulator goes into an SDK of its own on the workspace's volume.
set -euo pipefail
sdk=/workspace/.android-emulator
export JAVA_HOME=/opt/jdk-21 ANDROID_HOME=$sdk ANDROID_SDK_ROOT=$sdk ANDROID_AVD_HOME=$sdk/avd
platform=$(ls /opt/android-sdk/platforms | sort -V | tail -1)
image="system-images;$platform;google_apis;x86_64"
tools=$sdk/cmdline-tools/latest/bin

booted() { [ "$(timeout 5 adb -e shell getprop sys.boot_completed 2>/dev/null | tr -d '\r')" = 1 ]; }
if booted; then echo "An emulator runs already."; exit 0; fi

mkdir -p "$ANDROID_AVD_HOME"
exec 9>"$sdk/lock"
flock 9 # other agents of the workspace use it too
if [ ! -e "$sdk/ready-$platform" ]; then
  echo "Getting the emulator and $image. This takes some minutes."
  mkdir -p "$sdk/cmdline-tools"
  rm -rf "$sdk/cmdline-tools/latest"
  cp -r /opt/android-sdk/cmdline-tools/latest "$sdk/cmdline-tools/latest" # a link would lead back to the image's SDK
  (yes || true) | "$tools/sdkmanager" --sdk_root="$sdk" --install emulator platform-tools "$image" >"$sdk/install.log" 2>&1 ||
    { tail -5 "$sdk/install.log" >&2; exit 1; }
  echo no | "$tools/avdmanager" create avd -n qits -k "$image" -d pixel_6 --force >"$sdk/avd.log" 2>&1 ||
    { tail -5 "$sdk/avd.log" >&2; exit 1; }
  touch "$sdk/ready-$platform"
fi
if ! booted; then
  nohup setsid "$sdk/emulator/emulator" -avd qits -no-window -no-audio -no-boot-anim -no-snapshot \
    -gpu swiftshader_indirect -memory 2048 >"$sdk/emulator.log" 2>&1 </dev/null 9>&- &
  for _ in $(seq 1 120); do
    if booted; then break; fi
    sleep 2
  done
fi
booted || { echo "The emulator did not boot within 4 minutes. $sdk/emulator.log says more:" >&2; tail -5 "$sdk/emulator.log" >&2; exit 1; }
echo "The emulator runs."

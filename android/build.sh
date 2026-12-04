#!/bin/bash
# usage: KPW=<keystore pw> ./build.sh   -> MClipboard.apk
set -e
export JAVA_HOME=~/build/jdk17 PATH=~/build/jdk17/bin:$PATH
BT=~/build/sdk/build-tools/34.0.0; AJ=~/build/sdk/platforms/android-34/android.jar
cd ~/build/android
rm -rf classes dex out gen; mkdir -p classes dex out gen
$BT/aapt2 compile --dir res -o out/res.zip
$BT/aapt2 link -o out/base.apk -I $AJ --manifest AndroidManifest.xml --java gen out/res.zip --min-sdk-version 24 --target-sdk-version 34
javac -encoding UTF-8 -source 8 -target 8 -cp $AJ -d classes $(find src gen -name '*.java') 2>&1 | grep -v 'warning\|^Note' || true
$BT/d8 --min-api 24 --lib $AJ --output dex $(find classes -name '*.class') 2>&1 | grep -v 'Warning\|warning' || true
cp out/base.apk out/app.apk && (cd dex && zip -q ../out/app.apk classes*.dex)
$BT/zipalign -f 4 out/app.apk out/aligned.apk
$BT/apksigner sign --ks ~/build/android/mclipboard.jks --ks-key-alias mclip --ks-pass env:KPW --key-pass env:KPW --out MClipboard.apk out/aligned.apk
rm -f MClipboard.apk.idsig
$BT/apksigner verify --print-certs MClipboard.apk | grep SHA-256
$BT/aapt dump badging MClipboard.apk | head -1
ls -l MClipboard.apk

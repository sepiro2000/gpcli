# Local Android test fixtures

The two signed archives contain the no-code Android manifest in this folder. They are only used as inputs for offline and loopback tests. There are no app sources from another project, private keys or Play credentials. These files are excluded from the distributable npm package. The local test certificate is self-signed. The tests check file format and signing markers independently of certificate expiry.

Rebuild in a fresh temporary directory with this AndroidManifest.xml, Android SDK platform 35, AAPT2, JDK 21 and Google bundletool 1.18.3. Set ANDROID_JAR and BUNDLETOOL to their absolute paths. The password below belongs only to a new disposable test key.

```sh
aapt2 link -I "$ANDROID_JAR" --manifest AndroidManifest.xml --proto-format -o base.zip
mkdir -p module/manifest
unzip -j base.zip AndroidManifest.xml -d module/manifest
unzip -j base.zip resources.pb -d module
(cd module && zip -qr ../module.zip .)
java -jar "$BUNDLETOOL" build-bundle --modules=module.zip --output=test.aab
keytool -genkeypair -alias gpclitest -dname 'CN=Local GPCLI test' -keystore mock.jks -storepass testonly -keypass testonly -keyalg RSA -validity 2
jarsigner -keystore mock.jks -storepass testonly test.aab gpclitest
java -jar "$BUNDLETOOL" validate --bundle=test.aab
java -jar "$BUNDLETOOL" build-apks --mode=universal --bundle=test.aab --output=install.apks --ks=mock.jks --ks-key-alias=gpclitest --ks-pass=pass:testonly --key-pass=pass:testonly
unzip -p install.apks universal.apk > test.apk
```

# ARM64 investigator material renewal

This renews the exact source, image, distribution and offline runtime proof for the current wrapper. It does not claim final SP06, live model, full assistant, or independent human acceptance.

- Linux ARM64 image `sha256:a64ca1827aa120aab0b73444f3388827e00b6ab9715b937c41204e05726370b0`; built with `--network=none --pull=false` from qualified cached base and 175 exact locked wheels.
- Corresponding source `sha256:8d23471706f3887761b8b832bd77e5033006b7623ef4ca49945af4bdea757ae5`; prepared under OS network denial, including publisher source artifacts, original notices, frozen base/native/Cargo inputs and current GPL wrapper.
- All 170 investigator tests passed against `/app/src` in that image, on aarch64, without network or persistent writes. Model/provider behavior uses unit test doubles. No real model service or credential was supplied.
- Earlier test-driver failures (missing py shim and shared profile fixtures) are retained in attempt logs; no product assertion was weakened.
- PyRCA remains disabled/excluded. AMD64 remains deferred. Existing live-chain evidence retains its own historical source/image binding; it is not relabeled as this image.

See `investigator-native-acceptance.json`, `investigator-native-tests.log`, `investigator-source-prepare.log`, `investigator-image-build.log`, and `candidate-oci-export.json` in this directory for exact identities. Main cluster and active release tags were not changed.

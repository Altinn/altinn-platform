# Changelog

## [1.9.2](https://github.com/Altinn/altinn-platform/compare/dis-console-v1.9.1...dis-console-v1.9.2) (2026-12-18)


### Bug Fixes

* **deps:** update golang builder images to 1.27.5 ([#4647](https://github.com/Altinn/altinn-platform/issues/4647)) ([14081f7](https://github.com/Altinn/altinn-platform/commit/14081f7a39c20e55b17892a72702599b399fcc8c))


### Dependency Updates

* update golang.org/x/net to v0.64.0 (GO-2026-7051) ([#4614](https://github.com/Altinn/altinn-platform/issues/4614)) ([5b4234b](https://github.com/Altinn/altinn-platform/commit/5b4234b07bf61863a9f3f62098d2b16c4d920fa4))
* update module github.com/go-openapi/swag/yamlutils to v0.27.1 [security] ([#4608](https://github.com/Altinn/altinn-platform/issues/4608)) ([0696bbc](https://github.com/Altinn/altinn-platform/commit/0696bbc13c91ca13c029e96d872e6cba4ac57a97))

## [1.9.1](https://github.com/Altinn/altinn-platform/compare/dis-console-v1.9.0...dis-console-v1.9.1) (2026-10-23)


### Bug Fixes

* **deps:** update golang builder images to 1.27.3 ([#4291](https://github.com/Altinn/altinn-platform/issues/4291)) ([63918a5](https://github.com/Altinn/altinn-platform/commit/63918a5ef1b5c7f16e41a80180758319d2c768be))


### Dependency Updates

* update dockerfile non-major dependencies ([#3929](https://github.com/Altinn/altinn-platform/issues/3929)) ([e1a185a](https://github.com/Altinn/altinn-platform/commit/e1a185a220861c8903395b93f048e48a3a5e212c))

## [1.9.0](https://github.com/Altinn/altinn-platform/compare/dis-console-v1.8.0...dis-console-v1.9.0) (2026-10-22)


### Features

* **dis-console:** read the cache password from the mounted Secret file on every connection ([#4231](https://github.com/Altinn/altinn-platform/issues/4231)) ([65c807c](https://github.com/Altinn/altinn-platform/commit/65c807c1c9da2e28aeb106f3570e0af140aa2680))


### Bug Fixes

* **deps:** build Go images with golang 1.26.10 ([#4263](https://github.com/Altinn/altinn-platform/issues/4263)) ([de514a3](https://github.com/Altinn/altinn-platform/commit/de514a3cbf7593e42f20eafd4c221b3cc17e0087))
* **deps:** bump grpc, otel and x/net to clear Go security advisories ([#4259](https://github.com/Altinn/altinn-platform/issues/4259)) ([b68ed8b](https://github.com/Altinn/altinn-platform/commit/b68ed8b590bd721fd6f94cf8fbec3ae6c9f82717))

## [1.8.0](https://github.com/Altinn/altinn-platform/compare/dis-console-v1.7.3...dis-console-v1.8.0) (2026-09-17)


### Features

* **dis-console:** add a sweep cache package that remembers object hashes in Valkey ([#4065](https://github.com/Altinn/altinn-platform/issues/4065)) ([ee5545f](https://github.com/Altinn/altinn-platform/commit/ee5545f0d5fad68316261d0855b47378598a9b94))
* **dis-console:** let the agent skip unchanged objects with the sweep cache ([#4067](https://github.com/Altinn/altinn-platform/issues/4067)) ([b8be978](https://github.com/Altinn/altinn-platform/commit/b8be97897c5f9d16f267505f6cc516ca703cb73d))


### Bug Fixes

* **deps:** bump golang builder images to 1.26.6 to clear Trivy stdlib HIGH CVEs ([#3946](https://github.com/Altinn/altinn-platform/issues/3946)) ([579cc6d](https://github.com/Altinn/altinn-platform/commit/579cc6d05c1abe07709ed9742124d0585c23adb8))

## [1.7.3](https://github.com/Altinn/altinn-platform/compare/dis-console-v1.7.2...dis-console-v1.7.3) (2026-07-31)


### Bug Fixes

* **dis-console:** attribute helm workloads via origin labels with release-claim tie-break ([#3848](https://github.com/Altinn/altinn-platform/issues/3848)) ([be0b05f](https://github.com/Altinn/altinn-platform/commit/be0b05f0b4813985d9d99b8a568b78e43eaedfd7))

## [1.7.2](https://github.com/Altinn/altinn-platform/compare/dis-console-v1.7.1...dis-console-v1.7.2) (2026-07-29)


### Bug Fixes

* **dis-console:** project workload revision from the primary container's image tag ([#3845](https://github.com/Altinn/altinn-platform/issues/3845)) ([9dd0a8f](https://github.com/Altinn/altinn-platform/commit/9dd0a8fc16c3ec0c53d17c5081d151e958c878d9))

## [1.7.1](https://github.com/Altinn/altinn-platform/compare/dis-console-v1.7.0...dis-console-v1.7.1) (2026-07-24)


### Bug Fixes

* **dis-console:** mirror Helm-managed workloads and resolve their HelmRelease owner ([#3841](https://github.com/Altinn/altinn-platform/issues/3841)) ([9336e53](https://github.com/Altinn/altinn-platform/commit/9336e53742e854b8c96bd21c401331ab9d2f1a7c))

## [1.7.0](https://github.com/Altinn/altinn-platform/compare/dis-console-v1.6.0...dis-console-v1.7.0) (2026-07-23)


### Features

* **dis-console:** sweep GitOps-applied workloads and surface container images ([#3836](https://github.com/Altinn/altinn-platform/issues/3836)) ([33d21f2](https://github.com/Altinn/altinn-platform/commit/33d21f2f8fc8e0f29388e1f87a5a3383e8d13785))

## [1.6.0](https://github.com/Altinn/altinn-platform/compare/dis-console-v1.5.0...dis-console-v1.6.0) (2026-07-15)


### Features

* **dis-console:** add --event-retention to purge aged status events ([#3822](https://github.com/Altinn/altinn-platform/issues/3822)) ([312d067](https://github.com/Altinn/altinn-platform/commit/312d067566a1d72a16c3507bf252354ea8a0a054))
* **dis-console:** track base-layer OCI artifacts and their applied-object inventory ([#3820](https://github.com/Altinn/altinn-platform/issues/3820)) ([b9c7c0e](https://github.com/Altinn/altinn-platform/commit/b9c7c0e44163a12104353015cb355937ef5b2fe5))


### Bug Fixes

* **dis-console:** backfill appliedBy into the central mirror for pre-existing rows ([#3812](https://github.com/Altinn/altinn-platform/issues/3812)) ([f7db0d0](https://github.com/Altinn/altinn-platform/commit/f7db0d0d104fc6380a4bd9f2fe47742a67a42ca0))

## [1.5.0](https://github.com/Altinn/altinn-platform/compare/dis-console-v1.4.0...dis-console-v1.5.0) (2026-07-03)


### Features

* **dis-console:** project the owning Kustomization (appliedBy) into normalized resources ([#3793](https://github.com/Altinn/altinn-platform/issues/3793)) ([fdddca1](https://github.com/Altinn/altinn-platform/commit/fdddca15c257fd2cb68473d95306276fe1652d83))

## [1.4.0](https://github.com/Altinn/altinn-platform/compare/dis-console-v1.3.1...dis-console-v1.4.0) (2026-07-03)


### Features

* **dis-console:** sweep DIS custom resources and project azureResourceId + parent ([#3785](https://github.com/Altinn/altinn-platform/issues/3785)) ([39f674d](https://github.com/Altinn/altinn-platform/commit/39f674db9670d9724983ede1fb724bbbcfbee978))

## [1.3.1](https://github.com/Altinn/altinn-platform/compare/dis-console-v1.3.0...dis-console-v1.3.1) (2026-06-24)


### Bug Fixes

* **dis-console:** bump golang.org/x/crypto to v0.52.0+ for 8 HIGH CVEs ([#3753](https://github.com/Altinn/altinn-platform/issues/3753)) ([4701fde](https://github.com/Altinn/altinn-platform/commit/4701fdefa1d2791f4fe8d98f7077f63b4b170704))

## [1.3.0](https://github.com/Altinn/altinn-platform/compare/dis-console-v1.2.0...dis-console-v1.3.0) (2026-06-23)


### Features

* **dis-console:** status history on the resource detail endpoint ([#3737](https://github.com/Altinn/altinn-platform/issues/3737)) ([937b770](https://github.com/Altinn/altinn-platform/commit/937b770952055fb2bc96658578f6fcf25d0f088d))

## [1.2.0](https://github.com/Altinn/altinn-platform/compare/dis-console-v1.1.0...dis-console-v1.2.0) (2026-06-18)


### Features

* **dis-console:** agent/server split + write hygiene + typed Flux reader ([#3726](https://github.com/Altinn/altinn-platform/issues/3726)) ([4f3fec2](https://github.com/Altinn/altinn-platform/commit/4f3fec2ce935deaa932e5679f3391e14a68421be))
* **dis-console:** server — central sync engine + fleet API ([#3734](https://github.com/Altinn/altinn-platform/issues/3734)) ([6e37f47](https://github.com/Altinn/altinn-platform/commit/6e37f4711a35c04ca7562752b91b7091a223e730))

## [1.1.0](https://github.com/Altinn/altinn-platform/compare/dis-console-v1.0.0...dis-console-v1.1.0) (2026-06-04)


### Features

* **dis-console:** Postgres persistence (poll-and-store) + Kind e2e ([#3637](https://github.com/Altinn/altinn-platform/issues/3637)) ([9e74e98](https://github.com/Altinn/altinn-platform/commit/9e74e98fe9eda1d3034004eb67a7a911693ace09))

## 1.0.0 (2026-06-03)


### Features

* **dis-console:** read Flux state and serve a JSON API ([#3629](https://github.com/Altinn/altinn-platform/issues/3629)) ([d608a39](https://github.com/Altinn/altinn-platform/commit/d608a39989969146a408fbcfe4d72de7df2038c3))

# Changelog

## [0.4.4](https://github.com/Altinn/altinn-platform/compare/dis-identity-v0.4.3...dis-identity-v0.4.4) (2026-12-18)


### Bug Fixes

* **deps:** update golang builder images to 1.27.5 ([#4647](https://github.com/Altinn/altinn-platform/issues/4647)) ([14081f7](https://github.com/Altinn/altinn-platform/commit/14081f7a39c20e55b17892a72702599b399fcc8c))


### Dependency Updates

* update golang.org/x/net to v0.64.0 (GO-2026-7051) ([#4614](https://github.com/Altinn/altinn-platform/issues/4614)) ([5b4234b](https://github.com/Altinn/altinn-platform/commit/5b4234b07bf61863a9f3f62098d2b16c4d920fa4))
* update module go.opentelemetry.io/otel/sdk to v1.47.0 [security] ([#4444](https://github.com/Altinn/altinn-platform/issues/4444)) ([4e88bb4](https://github.com/Altinn/altinn-platform/commit/4e88bb4b45168b9537a513ea91bcd7f7c304eb2d))

## [0.4.3](https://github.com/Altinn/altinn-platform/compare/dis-identity-v0.4.2...dis-identity-v0.4.3) (2026-10-23)


### Dependency Updates

* update services/dis identity operator to kubebuilder 4.16.0 ([#4295](https://github.com/Altinn/altinn-platform/issues/4295)) ([4138d57](https://github.com/Altinn/altinn-platform/commit/4138d57f5d4a6b0adcc4c5e76be5a89b19bc3729))

## [0.4.2](https://github.com/Altinn/altinn-platform/compare/dis-identity-v0.4.1...dis-identity-v0.4.2) (2026-10-23)


### Bug Fixes

* **deps:** update golang builder images to 1.27.3 ([#4291](https://github.com/Altinn/altinn-platform/issues/4291)) ([63918a5](https://github.com/Altinn/altinn-platform/commit/63918a5ef1b5c7f16e41a80180758319d2c768be))

## [0.4.1](https://github.com/Altinn/altinn-platform/compare/dis-identity-v0.4.0...dis-identity-v0.4.1) (2026-10-22)


### Dependency Updates

* update actions/checkout digest to d23441a ([#3833](https://github.com/Altinn/altinn-platform/issues/3833)) ([3f65ca1](https://github.com/Altinn/altinn-platform/commit/3f65ca194367d67ec5c315f81a1d37493a60ab77))
* update actions/setup-go digest to 924ae3a ([#3834](https://github.com/Altinn/altinn-platform/issues/3834)) ([c7fcff2](https://github.com/Altinn/altinn-platform/commit/c7fcff2abfc9c1eaa50109d05bf05b1359fc7812))

## [0.4.0](https://github.com/Altinn/altinn-platform/compare/dis-identity-v0.3.0...dis-identity-v0.4.0) (2026-10-21)


### Features

* **dis-operators:** apply RFC 0007 finops base tags to operator-created Azure resources ([#3856](https://github.com/Altinn/altinn-platform/issues/3856)) ([e4e3591](https://github.com/Altinn/altinn-platform/commit/e4e359128a002a3dbdc71dbd70c46146d4fdd04c))


### Bug Fixes

* **deps:** build Go images with golang 1.26.10 ([#4263](https://github.com/Altinn/altinn-platform/issues/4263)) ([de514a3](https://github.com/Altinn/altinn-platform/commit/de514a3cbf7593e42f20eafd4c221b3cc17e0087))
* **deps:** bump golang builder images to 1.26.6 to clear Trivy stdlib HIGH CVEs ([#3946](https://github.com/Altinn/altinn-platform/issues/3946)) ([579cc6d](https://github.com/Altinn/altinn-platform/commit/579cc6d05c1abe07709ed9742124d0585c23adb8))
* **deps:** bump grpc, otel and x/net to clear Go security advisories ([#4259](https://github.com/Altinn/altinn-platform/issues/4259)) ([b68ed8b](https://github.com/Altinn/altinn-platform/commit/b68ed8b590bd721fd6f94cf8fbec3ae6c9f82717))
* **deps:** remediate govulncheck + Trivy CVEs (grpc, x/text, Go 1.26.5) ([#3854](https://github.com/Altinn/altinn-platform/issues/3854)) ([2fb8b07](https://github.com/Altinn/altinn-platform/commit/2fb8b07d47d63b6ff8cc87cb415daf4e32d85dd9))

## [0.3.0](https://github.com/Altinn/altinn-platform/compare/dis-identity-v0.2.5...dis-identity-v0.3.0) (2026-07-03)


### Features

* **dis-operators:** surface status.resourceId on DatabaseServer and ApplicationIdentity ([#3786](https://github.com/Altinn/altinn-platform/issues/3786)) ([68751c1](https://github.com/Altinn/altinn-platform/commit/68751c1160eb4df8df1302e50ce100c779fe8f58))


### Bug Fixes

* **dis-operators:** pin e2e to a dedicated Kind kubeconfig ([#3727](https://github.com/Altinn/altinn-platform/issues/3727)) ([20fb836](https://github.com/Altinn/altinn-platform/commit/20fb8367683bf88021897597d3d156e32ed064c5))
* **dis-operators:** resolve goconst lint debt under golangci-lint v2.12.2 ([#3729](https://github.com/Altinn/altinn-platform/issues/3729)) ([a8b99a5](https://github.com/Altinn/altinn-platform/commit/a8b99a541e7be41f0e5e9ebcda632ba53e585562))


### Dependency Updates

* update actions/checkout digest to df4cb1c ([#3653](https://github.com/Altinn/altinn-platform/issues/3653)) ([44353b4](https://github.com/Altinn/altinn-platform/commit/44353b47ad5f9312641b244e2bb32b202c2e084b))

## [0.2.5](https://github.com/Altinn/altinn-platform/compare/dis-identity-v0.2.4...dis-identity-v0.2.5) (2026-05-26)


### Dependency Updates

* update github-actions non-major dependencies ([#3528](https://github.com/Altinn/altinn-platform/issues/3528)) ([a48285f](https://github.com/Altinn/altinn-platform/commit/a48285ff1a562e67cc4ddc4ff1b958d4f01ea426))

## [0.2.4](https://github.com/Altinn/altinn-platform/compare/dis-identity-v0.2.3...dis-identity-v0.2.4) (2026-05-26)


### Bug Fixes

* update golang.org/x/net to v0.55.0 to fix GO-2026-5026 ([#3552](https://github.com/Altinn/altinn-platform/issues/3552)) ([ee5738e](https://github.com/Altinn/altinn-platform/commit/ee5738ea01a69944efa8ba578e8ff6707e758a96))

## [0.2.3](https://github.com/Altinn/altinn-platform/compare/dis-identity-v0.2.2...dis-identity-v0.2.3) (2026-05-22)


### Dependency Updates

* update gomod non-major dependencies ([#3024](https://github.com/Altinn/altinn-platform/issues/3024)) ([0cd0452](https://github.com/Altinn/altinn-platform/commit/0cd0452c9083e202fca6a9fd4a047d5e364cd587))

## [0.2.2](https://github.com/Altinn/altinn-platform/compare/dis-identity-v0.2.1...dis-identity-v0.2.2) (2026-05-22)


### Dependency Updates

* bump grpc-GO to 1.79.3 ([#3269](https://github.com/Altinn/altinn-platform/issues/3269)) ([9166356](https://github.com/Altinn/altinn-platform/commit/916635673abdde61b55ebb24addd51ff4b159f85))
* update actions/setup-go digest to 4a36011 ([#3191](https://github.com/Altinn/altinn-platform/issues/3191)) ([3c78f2b](https://github.com/Altinn/altinn-platform/commit/3c78f2b53ad80d613b3c2f7ec686ddf9212829ef))
* update dockerfile non-major dependencies ([#3382](https://github.com/Altinn/altinn-platform/issues/3382)) ([f0e15d1](https://github.com/Altinn/altinn-platform/commit/f0e15d1823a539184149f82e0ab15493a393f4a8))
* update gcr.io/distroless/static:nonroot docker digest to 963fa6c ([#3466](https://github.com/Altinn/altinn-platform/issues/3466)) ([a17762f](https://github.com/Altinn/altinn-platform/commit/a17762f295ad24e80eefe0f78f19696d56af0a92))
* update gcr.io/distroless/static:nonroot docker digest to e3f9456 ([#3283](https://github.com/Altinn/altinn-platform/issues/3283)) ([dd7b157](https://github.com/Altinn/altinn-platform/commit/dd7b1578787e084472d1e5b5c6ed8a241afd6cdd))
* update github-actions non-major dependencies ([#3018](https://github.com/Altinn/altinn-platform/issues/3018)) ([100ab8d](https://github.com/Altinn/altinn-platform/commit/100ab8d5d0b9f413983c4b6ca7b5baac6afe51ed))
* update golangci/golangci-lint-action action to v9 ([#3378](https://github.com/Altinn/altinn-platform/issues/3378)) ([7184911](https://github.com/Altinn/altinn-platform/commit/7184911a4fb241f65d7917f3bd04383d6f9aa38f))

## [0.2.1](https://github.com/Altinn/altinn-platform/compare/dis-identity-v0.2.0...dis-identity-v0.2.1) (2026-03-20)


### Dependency Updates

* update actions/checkout digest to de0fac2 ([#3062](https://github.com/Altinn/altinn-platform/issues/3062)) ([9bc47e2](https://github.com/Altinn/altinn-platform/commit/9bc47e2988c19a2a3d945b6dab755bd9c468b847))

## [0.2.0](https://github.com/Altinn/altinn-platform/compare/dis-identity-v0.1.1...dis-identity-v0.2.0) (2026-02-27)


### ⚠ BREAKING CHANGES

* add configuration and code to add tenant-id annotation to service account ([#3175](https://github.com/Altinn/altinn-platform/issues/3175))

### Features

* add configuration and code to add tenant-id annotation to service account ([#3175](https://github.com/Altinn/altinn-platform/issues/3175)) ([ffbff40](https://github.com/Altinn/altinn-platform/commit/ffbff408efd2bb9af1be418e5920418b06581f2c))

## [0.1.1](https://github.com/Altinn/altinn-platform/compare/dis-identity-v0.1.0...dis-identity-v0.1.1) (2026-02-27)


### Bug Fixes

* **dis-identity:** add correct client-id annotation to service account ([#3171](https://github.com/Altinn/altinn-platform/issues/3171)) ([73ac799](https://github.com/Altinn/altinn-platform/commit/73ac799003ce7c5327a3379c5a28cfef171b0f11))


### Dependency Updates

* update gcr.io/distroless/static:nonroot docker digest to 0376b51 ([#3131](https://github.com/Altinn/altinn-platform/issues/3131)) ([4b1a7bf](https://github.com/Altinn/altinn-platform/commit/4b1a7bff67199a92ebc3ca9506eef388e0b5062d))

## [0.1.0](https://github.com/Altinn/altinn-platform/compare/dis-identity-v0.0.4...dis-identity-v0.1.0) (2026-02-26)


### Features

* **ci:** add auto workflows for kubebuilder base operators ([#2249](https://github.com/Altinn/altinn-platform/issues/2249)) ([9ee2da4](https://github.com/Altinn/altinn-platform/commit/9ee2da44f00caa05ddec640beff6c20e8e40a1f8))


### Bug Fixes

* **deps:** update gomod non-major dependencies ([#2364](https://github.com/Altinn/altinn-platform/issues/2364)) ([aaad71d](https://github.com/Altinn/altinn-platform/commit/aaad71d9dda0cddad3df72e8a56abc9b53d56a0e))
* **deps:** update gomod non-major dependencies ([#2422](https://github.com/Altinn/altinn-platform/issues/2422)) ([678a5e6](https://github.com/Altinn/altinn-platform/commit/678a5e6dbf11758b2d3949dda1162c026242fbd3))
* **deps:** update gomod non-major dependencies ([#2482](https://github.com/Altinn/altinn-platform/issues/2482)) ([ca54fca](https://github.com/Altinn/altinn-platform/commit/ca54fcad483da4a6ed5fb277c59a99a6d0d3c5f7))
* dis-identity scaffold update: v4.8.0 -&gt; v4.9.0 ([#2664](https://github.com/Altinn/altinn-platform/issues/2664)) ([1c768b5](https://github.com/Altinn/altinn-platform/commit/1c768b55be5fc4fea7f3206c2327ec36e983640b))


### Dependency Updates

* update actions/checkout action to v5 ([#2710](https://github.com/Altinn/altinn-platform/issues/2710)) ([ecb6ba9](https://github.com/Altinn/altinn-platform/commit/ecb6ba9837235c5a07b85ed56cb2988f75205614))
* update actions/checkout action to v6 ([#2716](https://github.com/Altinn/altinn-platform/issues/2716)) ([ebfd5ac](https://github.com/Altinn/altinn-platform/commit/ebfd5ac6befe03fb64fa0539c600d37776bac9d9))
* update actions/checkout action to v6.0.1 ([#2750](https://github.com/Altinn/altinn-platform/issues/2750)) ([874104f](https://github.com/Altinn/altinn-platform/commit/874104ffa4f75053f0abcfd3fe5b711ed8fb10b4))
* update actions/setup-go digest to 7a3fe6c ([#2927](https://github.com/Altinn/altinn-platform/issues/2927)) ([bbf1efc](https://github.com/Altinn/altinn-platform/commit/bbf1efcd8b0271820c55bc58d37ed6bf40e882b4))
* update docker.io/golang:1.25.5 docker digest to 8bbd140 ([#2796](https://github.com/Altinn/altinn-platform/issues/2796)) ([0be6bf2](https://github.com/Altinn/altinn-platform/commit/0be6bf2f191006bb8011ebe55071c6796945cafa))
* update dockerfile non-major dependencies ([#2715](https://github.com/Altinn/altinn-platform/issues/2715)) ([8980089](https://github.com/Altinn/altinn-platform/commit/8980089c23bdcccf632ad41480d7e237b138e14b))
* update dockerfile non-major dependencies ([#2989](https://github.com/Altinn/altinn-platform/issues/2989)) ([2989b2b](https://github.com/Altinn/altinn-platform/commit/2989b2bca852ea641a8b6c4a97d4e9b565c67316))
* update dockerfile non-major dependencies ([#3050](https://github.com/Altinn/altinn-platform/issues/3050)) ([78f0a74](https://github.com/Altinn/altinn-platform/commit/78f0a74ec0d91f22fb0802156931a654c3ef57cf))
* update gcr.io/distroless/static:nonroot docker digest to 2b7c93f ([#2749](https://github.com/Altinn/altinn-platform/issues/2749)) ([9bece8c](https://github.com/Altinn/altinn-platform/commit/9bece8c2bba210de92be2b411a42a26f9a181980))
* update gcr.io/distroless/static:nonroot docker digest to cba10d7 ([#2893](https://github.com/Altinn/altinn-platform/issues/2893)) ([bcd4db3](https://github.com/Altinn/altinn-platform/commit/bcd4db3d5d60b35a78ff113bf030920c573afde7))
* update services/dis identity operator to kubebuilder 4.11.1 ([#3149](https://github.com/Altinn/altinn-platform/issues/3149)) ([2372a57](https://github.com/Altinn/altinn-platform/commit/2372a5759452cc5f265173051a75f31ef3a4894e))

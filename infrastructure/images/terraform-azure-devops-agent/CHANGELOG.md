# Changelog

## [0.13.0](https://github.com/Altinn/altinn-platform/compare/tf-azdev-agent-0.12.0...tf-azdev-agent-0.13.0) (2026-12-09)


### Features

* **tf-azdev-agent:** add yq and rsync ([#4584](https://github.com/Altinn/altinn-platform/issues/4584)) ([0da1fba](https://github.com/Altinn/altinn-platform/commit/0da1fba316a12f517b69e2c67013a2d1bc4ae2f8))

## [0.12.0](https://github.com/Altinn/altinn-platform/compare/tf-azdev-agent-0.11.0...tf-azdev-agent-0.12.0) (2026-10-30)


### Features

* **tf-azdev-agent:** use azure-devops-agent 1.4.0 (Ubuntu 26.04) ([#4352](https://github.com/Altinn/altinn-platform/issues/4352)) ([8775c7d](https://github.com/Altinn/altinn-platform/commit/8775c7d5f7e8c36e8b2a69885fa63d9dad27ed40))

## [0.11.0](https://github.com/Altinn/altinn-platform/compare/tf-azdev-agent-0.10.1...tf-azdev-agent-0.11.0) (2026-10-29)


### Features

* **tf-azdev-agent:** install PowerShell from the GitHub release ([#4334](https://github.com/Altinn/altinn-platform/issues/4334)) ([2925597](https://github.com/Altinn/altinn-platform/commit/2925597aa16572d81e37fde1c74d9145ac8bb281))

## [0.10.1](https://github.com/Altinn/altinn-platform/compare/tf-azdev-agent-0.10.0...tf-azdev-agent-0.10.1) (2026-10-13)


### Bug Fixes

* **tf-azdev-agent:** ignore upstream CVEs in azure-cli and kubectl/helm ([#4189](https://github.com/Altinn/altinn-platform/issues/4189)) ([4f4c863](https://github.com/Altinn/altinn-platform/commit/4f4c86340a5f82018713b1f74770b4e5b04e7165))


### Dependency Updates

* update dependency helm to v4.3.0 ([#3708](https://github.com/Altinn/altinn-platform/issues/3708)) ([c7b8684](https://github.com/Altinn/altinn-platform/commit/c7b8684cc9ffdfda48ede8410bdcd65b1f39fd91))
* update dependency kubectl to v1.37.0 ([#4073](https://github.com/Altinn/altinn-platform/issues/4073)) ([02584ff](https://github.com/Altinn/altinn-platform/commit/02584ff18b2b366b81cfabb0ee648f0a61108962))
* update dependency kubectl to v1.37.1 ([#4187](https://github.com/Altinn/altinn-platform/issues/4187)) ([79b375c](https://github.com/Altinn/altinn-platform/commit/79b375c09cb3e9b1a50e0676f36d9286fb82c731))

## [0.10.0](https://github.com/Altinn/altinn-platform/compare/tf-azdev-agent-0.9.6...tf-azdev-agent-0.10.0) (2026-09-02)


### Features

* **tf-azdev-agent:** authenticate git with a GitHub App token ([#3989](https://github.com/Altinn/altinn-platform/issues/3989)) ([1a8076d](https://github.com/Altinn/altinn-platform/commit/1a8076ddfa7bb6aeefab72a0dbd62f435ab3a586))


### Dependency Updates

* update dependency kubectl to v1.36.4 ([#3690](https://github.com/Altinn/altinn-platform/issues/3690)) ([0996654](https://github.com/Altinn/altinn-platform/commit/09966542a82c5f0c497a3d729d0fe99ac2a8f33b))
* upgrade to latest version of azure-devops-agent ([#3962](https://github.com/Altinn/altinn-platform/issues/3962)) ([db2ec87](https://github.com/Altinn/altinn-platform/commit/db2ec8783c952312453fb03a53d77ddf74e48d01))

## [0.9.6](https://github.com/Altinn/altinn-platform/compare/tf-azdev-agent-0.9.5...tf-azdev-agent-0.9.6) (2026-06-05)


### Bug Fixes

* Add CVE-2026-42504 to trivyignore ([#3651](https://github.com/Altinn/altinn-platform/issues/3651)) ([e095eaa](https://github.com/Altinn/altinn-platform/commit/e095eaa67ba630897e9b488a933c8ebb82b36732))

## [0.9.5](https://github.com/Altinn/altinn-platform/compare/tf-azdev-agent-0.9.4...tf-azdev-agent-0.9.5) (2026-06-05)


### Bug Fixes

* **tf-azdev-agent:** suppress Go stdlib CVE-2026-39823/39825/39826 in trivyignore ([#3625](https://github.com/Altinn/altinn-platform/issues/3625)) ([1ca65cb](https://github.com/Altinn/altinn-platform/commit/1ca65cb05324c1499045bf9ad3d1795eb384f0f1))

## [0.9.4](https://github.com/Altinn/altinn-platform/compare/tf-azdev-agent-0.9.3...tf-azdev-agent-0.9.4) (2026-05-26)


### Dependency Updates

* update dependency helm to v4 ([#3532](https://github.com/Altinn/altinn-platform/issues/3532)) ([2dbdbf5](https://github.com/Altinn/altinn-platform/commit/2dbdbf50a810f32f36876f316149ee568b98f138))

## [0.9.3](https://github.com/Altinn/altinn-platform/compare/tf-azdev-agent-0.9.2...tf-azdev-agent-0.9.3) (2026-05-26)


### Dependency Updates

* update dependency helm to v3.21.0 ([#3524](https://github.com/Altinn/altinn-platform/issues/3524)) ([3867152](https://github.com/Altinn/altinn-platform/commit/3867152ac0f7669f4fa0ceb6c8829d334d8d9c2b))

## [0.9.2](https://github.com/Altinn/altinn-platform/compare/tf-azdev-agent-0.9.1...tf-azdev-agent-0.9.2) (2026-05-22)


### Dependency Updates

* update dependency kubectl to v1.36.1 ([#3520](https://github.com/Altinn/altinn-platform/issues/3520)) ([83da30c](https://github.com/Altinn/altinn-platform/commit/83da30ce313ebd1f26f2c5b4e7e3ff2a9770d9b0))

## [0.9.1](https://github.com/Altinn/altinn-platform/compare/tf-azdev-agent-0.9.0...tf-azdev-agent-0.9.1) (2026-04-29)


### Bug Fixes

* Update kubectl and helm versions, ignore golang CVEs ([#3403](https://github.com/Altinn/altinn-platform/issues/3403)) ([4737da7](https://github.com/Altinn/altinn-platform/commit/4737da73001c493b33d57211af1d27bbe10a6232))

## [0.9.0](https://github.com/Altinn/altinn-platform/compare/tf-azdev-agent-0.8.3...tf-azdev-agent-0.9.0) (2026-04-29)


### Features

* Update azure-devops-agent base image to v1.2.7 ([#3399](https://github.com/Altinn/altinn-platform/issues/3399)) ([673f84a](https://github.com/Altinn/altinn-platform/commit/673f84a0b12ac9910281216f9f6fab715eb99c1d))

## [0.8.3](https://github.com/Altinn/altinn-platform/compare/tf-azdev-agent-0.8.2...tf-azdev-agent-0.8.3) (2026-01-22)


### Dependency Updates

* update dockerfile non-major dependencies ([#2989](https://github.com/Altinn/altinn-platform/issues/2989)) ([2989b2b](https://github.com/Altinn/altinn-platform/commit/2989b2bca852ea641a8b6c4a97d4e9b565c67316))

## [0.8.2](https://github.com/Altinn/altinn-platform/compare/tf-azdev-agent-0.8.1...tf-azdev-agent-0.8.2) (2026-01-14)


### Bug Fixes

* add missing ignore to upstream cve, remove fixed cve from ignore ([#2917](https://github.com/Altinn/altinn-platform/issues/2917)) ([2ad2f88](https://github.com/Altinn/altinn-platform/commit/2ad2f8891494303f4ea9b3d24678606284d9e6d0))

## [0.8.1](https://github.com/Altinn/altinn-platform/compare/tf-azdev-agent-0.8.0...tf-azdev-agent-0.8.1) (2026-01-14)


### Bug Fixes

* Temporary Add CVE exceptions to Trivy ignore file ([#2564](https://github.com/Altinn/altinn-platform/issues/2564)) ([1c32715](https://github.com/Altinn/altinn-platform/commit/1c32715bfbf87e82bcd32eff09b0f4f8ea5baafb))


### Dependency Updates

* update dependency helm to v3.19.4 ([#2812](https://github.com/Altinn/altinn-platform/issues/2812)) ([819956d](https://github.com/Altinn/altinn-platform/commit/819956daddb3a88670db7f0fb25e95376d4452aa))
* update dependency kubectl to v1.35.0 ([#2814](https://github.com/Altinn/altinn-platform/issues/2814)) ([408229b](https://github.com/Altinn/altinn-platform/commit/408229b4957e782fb09ffa2d8dacd87b43a12139))

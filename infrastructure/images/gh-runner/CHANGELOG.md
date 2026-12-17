# Changelog

## [0.12.1](https://github.com/Altinn/altinn-platform/compare/ghrunner-0.12.0...ghrunner-0.12.1) (2026-12-17)


### Bug Fixes

* **gh-runner:** exec run.sh so the app key is not left in the entrypoint's environment ([#4636](https://github.com/Altinn/altinn-platform/issues/4636)) ([0e8d09d](https://github.com/Altinn/altinn-platform/commit/0e8d09db69705a79ec564938faa52bbab9c4c95f))

## [0.12.0](https://github.com/Altinn/altinn-platform/compare/ghrunner-0.11.1...ghrunner-0.12.0) (2026-12-09)


### Features

* **gh-runners:** roll out runner image v0.11.1 to all repositories ([#4414](https://github.com/Altinn/altinn-platform/issues/4414)) ([952d3d9](https://github.com/Altinn/altinn-platform/commit/952d3d9945249c2f662e200d0a0c389161cd21e5))

## [0.11.1](https://github.com/Altinn/altinn-platform/compare/ghrunner-0.11.0...ghrunner-0.11.1) (2026-11-09)


### Bug Fixes

* **gh-runner:** install libatomic1 so Node 26 can run ([#4411](https://github.com/Altinn/altinn-platform/issues/4411)) ([9341ea4](https://github.com/Altinn/altinn-platform/commit/9341ea4fe2dc3abcbd4daaaa40f2c5129a590927))

## [0.11.0](https://github.com/Altinn/altinn-platform/compare/ghrunner-0.10.2...ghrunner-0.11.0) (2026-11-09)


### Features

* **gh-runner:** retry rate limited GitHub API calls and bump deps ([#4400](https://github.com/Altinn/altinn-platform/issues/4400)) ([9dbf24e](https://github.com/Altinn/altinn-platform/commit/9dbf24e3d5fdfee7c2deb4fd500b6429e7582508))

## [0.10.2](https://github.com/Altinn/altinn-platform/compare/ghrunner-0.10.1...ghrunner-0.10.2) (2026-10-23)


### Bug Fixes

* **gh-runner:** ignore upstream CVEs failing the image scan ([#4290](https://github.com/Altinn/altinn-platform/issues/4290)) ([4d8bb19](https://github.com/Altinn/altinn-platform/commit/4d8bb196278cb8476439ef03260e4b3a45a9e88f))

## [0.10.1](https://github.com/Altinn/altinn-platform/compare/ghrunner-0.10.0...ghrunner-0.10.1) (2026-10-13)


### Bug Fixes

* **gh-runner:** ignore upstream CVEs not fixable in the image ([124e4d4](https://github.com/Altinn/altinn-platform/commit/124e4d456dfe70742f3b351e5d8afb01217b3782))
* **gh-runner:** upgrade actions-runner to 2.338.0 and apply Ubuntu security updates ([#4188](https://github.com/Altinn/altinn-platform/issues/4188)) ([69ab3bf](https://github.com/Altinn/altinn-platform/commit/69ab3bf3cd7560da81efb5c2077128d2660e2154))
* the image actually installs curl and jq, not netcat ([#3973](https://github.com/Altinn/altinn-platform/issues/3973)) ([d64238f](https://github.com/Altinn/altinn-platform/commit/d64238f4d7e42b4122fbe50c7d9ada78cbedfd7a))


### Dependency Updates

* update dependency yq to v4.54.1 ([#3928](https://github.com/Altinn/altinn-platform/issues/3928)) ([28077a9](https://github.com/Altinn/altinn-platform/commit/28077a9443a97b75715faafe694b8baa031f52fd))

## [0.10.0](https://github.com/Altinn/altinn-platform/compare/ghrunner-0.9.1...ghrunner-0.10.0) (2026-08-17)


### Features

* Add yq to gh-runner Docker image ([#3893](https://github.com/Altinn/altinn-platform/issues/3893)) ([3146d6e](https://github.com/Altinn/altinn-platform/commit/3146d6efba5af22c366516540115bc924eda339d))

## [0.9.1](https://github.com/Altinn/altinn-platform/compare/ghrunner-0.9.0...ghrunner-0.9.1) (2026-05-31)


### Bug Fixes

* **gh-runner:** add CVE-2026-39823, CVE-2026-39825, CVE-2026-39826 to trivyignore ([#3599](https://github.com/Altinn/altinn-platform/issues/3599)) ([6a421d7](https://github.com/Altinn/altinn-platform/commit/6a421d7ce84d0e8c1b1a94eb6f2d3ec337a12fa6))

## [0.9.0](https://github.com/Altinn/altinn-platform/compare/ghrunner-0.8.0...ghrunner-0.9.0) (2026-05-27)


### Features

* Enable corepack in gh-runner image (yarn) ([#3583](https://github.com/Altinn/altinn-platform/issues/3583)) ([63c5126](https://github.com/Altinn/altinn-platform/commit/63c51269595603ce10f09ce49c2b6409b2f79132))


### Bug Fixes

* **gh-runner:** add CVE-2026-46680 to trivyignore ([#3588](https://github.com/Altinn/altinn-platform/issues/3588)) ([069dc83](https://github.com/Altinn/altinn-platform/commit/069dc838aa1c9ea8d76ecc289d7c91620f8bbff2))

## [0.8.0](https://github.com/Altinn/altinn-platform/compare/ghrunner-0.7.0...ghrunner-0.8.0) (2026-05-21)


### Features

* Add xz-utils to gh-runner Docker image ([#3490](https://github.com/Altinn/altinn-platform/issues/3490)) ([23e131b](https://github.com/Altinn/altinn-platform/commit/23e131b75ef7ab8ac996e3f99d03e5b27f00fac2))

## [0.7.0](https://github.com/Altinn/altinn-platform/compare/ghrunner-0.6.2...ghrunner-0.7.0) (2026-05-21)


### Features

* Add make to gh-runner Docker image ([#3487](https://github.com/Altinn/altinn-platform/issues/3487)) ([2c68e26](https://github.com/Altinn/altinn-platform/commit/2c68e264881ed83c609328729febd4280e34fb66))

## [0.6.2](https://github.com/Altinn/altinn-platform/compare/ghrunner-0.6.1...ghrunner-0.6.2) (2026-05-13)


### Bug Fixes

* Update gh-runner base image digest ([#3456](https://github.com/Altinn/altinn-platform/issues/3456)) ([47851aa](https://github.com/Altinn/altinn-platform/commit/47851aa6c7172747657d3bb8cc7fbd20bf4e9450))

## [0.6.1](https://github.com/Altinn/altinn-platform/compare/ghrunner-0.6.0...ghrunner-0.6.1) (2026-05-13)


### Bug Fixes

* Issue with gh-runner create work directory before config ([#3454](https://github.com/Altinn/altinn-platform/issues/3454)) ([400fa6c](https://github.com/Altinn/altinn-platform/commit/400fa6c7e4a24c6f78d343b3c1b980855cbde28f))

## [0.6.0](https://github.com/Altinn/altinn-platform/compare/ghrunner-0.5.0...ghrunner-0.6.0) (2026-04-27)


### Features

* Improve .trivyignore formatting and descriptions ([#3384](https://github.com/Altinn/altinn-platform/issues/3384)) ([be29ae6](https://github.com/Altinn/altinn-platform/commit/be29ae6720422555a8fa54ce92f2a26abb9a1adb))

## [0.5.0](https://github.com/Altinn/altinn-platform/compare/ghrunner-0.4.1...ghrunner-0.5.0) (2026-02-25)


### ⚠ BREAKING CHANGES

* Install Node.js 24 in GH runner Dockerfile ([#3147](https://github.com/Altinn/altinn-platform/issues/3147))

### Features

* Install Node.js 24 in GH runner Dockerfile ([#3147](https://github.com/Altinn/altinn-platform/issues/3147)) ([2ff313c](https://github.com/Altinn/altinn-platform/commit/2ff313c27b0094a892f7e352d5bc704885ed9275))

## [0.4.1](https://github.com/Altinn/altinn-platform/compare/ghrunner-0.4.0...ghrunner-0.4.1) (2026-01-22)


### Dependency Updates

* update dockerfile non-major dependencies ([#2989](https://github.com/Altinn/altinn-platform/issues/2989)) ([2989b2b](https://github.com/Altinn/altinn-platform/commit/2989b2bca852ea641a8b6c4a97d4e9b565c67316))

## [0.4.0](https://github.com/Altinn/altinn-platform/compare/ghrunner-0.3.0...ghrunner-0.4.0) (2026-01-20)


### Features

* Add uuid-runtime to GH runner image ([#2966](https://github.com/Altinn/altinn-platform/issues/2966)) ([bc68f89](https://github.com/Altinn/altinn-platform/commit/bc68f8931b4fb23fc9c67913398ff8919dafd00a))

## [0.3.0](https://github.com/Altinn/altinn-platform/compare/ghrunner-0.2.0...ghrunner-0.3.0) (2026-01-20)


### Features

* Install Azure CLI, Node.js 20, and GitHub CLI ([#2963](https://github.com/Altinn/altinn-platform/issues/2963)) ([7a69f7f](https://github.com/Altinn/altinn-platform/commit/7a69f7f41babc86cd464b20a343096b5bb295288))

## [0.2.0](https://github.com/Altinn/altinn-platform/compare/ghrunner-0.1.2...ghrunner-0.2.0) (2026-01-20)


### Features

* Add CVE-2026-23745 to gh-runner .trivyignore ([#2961](https://github.com/Altinn/altinn-platform/issues/2961)) ([2c189fe](https://github.com/Altinn/altinn-platform/commit/2c189fe1a67adb188305e090453ac4b8b3f3602e))

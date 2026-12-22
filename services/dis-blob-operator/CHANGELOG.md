# Changelog

## 0.1.0 (2026-12-22)


### Features

* **dis-blob-operator:** add a finalizer that writes the current deletion policy to ASO before the delete ([#4657](https://github.com/Altinn/altinn-platform/issues/4657)) ([8f17a90](https://github.com/Altinn/altinn-platform/commit/8f17a907da384e228ed1c8a6fec72a3e9c12bcce))
* **dis-blob-operator:** add the BlobContainer CRD and an empty controller ([#4627](https://github.com/Altinn/altinn-platform/issues/4627)) ([538f3fd](https://github.com/Altinn/altinn-platform/commit/538f3fd3ba359f69c5e1f40d09af16f840148564))
* **dis-blob-operator:** add the operator configuration and the storage account name ([#4612](https://github.com/Altinn/altinn-platform/issues/4612)) ([41ee756](https://github.com/Altinn/altinn-platform/commit/41ee75631fcc0ddf47b69844601ea95794116cb8))
* **dis-blob-operator:** add the StorageAccount CRD and an empty controller ([#4591](https://github.com/Altinn/altinn-platform/issues/4591)) ([1a139b5](https://github.com/Altinn/altinn-platform/commit/1a139b5d21adf3d2110b50f8ab70985dd9c30853))
* **dis-blob-operator:** build the ASO container of a BlobContainer ([#4650](https://github.com/Altinn/altinn-platform/issues/4650)) ([141c174](https://github.com/Altinn/altinn-platform/commit/141c174f7272939b43300142f640f59118e22bb9))
* **dis-blob-operator:** build the ASO StorageAccount and blob service of a StorageAccount ([#4626](https://github.com/Altinn/altinn-platform/issues/4626)) ([711cbf7](https://github.com/Altinn/altinn-platform/commit/711cbf7bfd4808cfbf193866b4034dc5c3c74689))
* **dis-blob-operator:** create the Azure container of a BlobContainer and report its status ([#4665](https://github.com/Altinn/altinn-platform/issues/4665)) ([09e1c47](https://github.com/Altinn/altinn-platform/commit/09e1c4711bcecab25648abea57d42a5e2de2c104))
* **dis-blob-operator:** create the storage account of a StorageAccount through ASO and report its state ([#4651](https://github.com/Altinn/altinn-platform/issues/4651)) ([e37117a](https://github.com/Altinn/altinn-platform/commit/e37117a47f28a73f9c45617c3dd8835a629ac015))
* **dis-blob-operator:** default storage accounts to Entra authorization and block cross-tenant replication ([#4656](https://github.com/Altinn/altinn-platform/issues/4656)) ([8ddf6f5](https://github.com/Altinn/altinn-platform/commit/8ddf6f53261ce4693fef958ca804fa1e35ff438a))
* **dis-blob-operator:** init project with the kubebuilder scaffold ([#4575](https://github.com/Altinn/altinn-platform/issues/4575)) ([b9b28d7](https://github.com/Altinn/altinn-platform/commit/b9b28d7914f3ae362f7af69cd0b2215f1e40ce62))
* **dis-blob-operator:** limit the StorageAccounts of each product namespace with a ResourceQuota ([#4658](https://github.com/Altinn/altinn-platform/issues/4658)) ([a2d4215](https://github.com/Altinn/altinn-platform/commit/a2d4215cf0508a43fee3762d157452ceed3cad63))


### Bug Fixes

* **deps:** update golang builder images to 1.27.5 ([#4647](https://github.com/Altinn/altinn-platform/issues/4647)) ([14081f7](https://github.com/Altinn/altinn-platform/commit/14081f7a39c20e55b17892a72702599b399fcc8c))


### Dependency Updates

* update golang.org/x/net to v0.64.0 (GO-2026-7051) ([#4614](https://github.com/Altinn/altinn-platform/issues/4614)) ([5b4234b](https://github.com/Altinn/altinn-platform/commit/5b4234b07bf61863a9f3f62098d2b16c4d920fa4))
* update module go.opentelemetry.io/otel/sdk to v1.47.0 [security] ([#4444](https://github.com/Altinn/altinn-platform/issues/4444)) ([4e88bb4](https://github.com/Altinn/altinn-platform/commit/4e88bb4b45168b9537a513ea91bcd7f7c304eb2d))

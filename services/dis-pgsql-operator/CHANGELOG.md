# Changelog

## [0.17.0](https://github.com/Altinn/altinn-platform/compare/dis-pgsql-v0.16.0...dis-pgsql-v0.17.0) (2026-12-23)


### Features

* **dis-pgsql-operator:** keep the Azure server when a DatabaseServer with deletionPolicy Retain is deleted ([#4666](https://github.com/Altinn/altinn-platform/issues/4666)) ([d842dfc](https://github.com/Altinn/altinn-platform/commit/d842dfcceacf09fa658fb02e5e7c0b8d3ab8d6b5)), closes [#4641](https://github.com/Altinn/altinn-platform/issues/4641)
* **dis-pgsql-operator:** let a team set the long-term backup of a DatabaseServer on or off ([#4673](https://github.com/Altinn/altinn-platform/issues/4673)) ([c901741](https://github.com/Altinn/altinn-platform/commit/c90174181cb97493be94654d038300ed9315be40))
* **dis-pgsql-operator:** reserve the subnet of a retained Azure server and continue on that server when the DatabaseServer is created again ([#4670](https://github.com/Altinn/altinn-platform/issues/4670)) ([a2fcb13](https://github.com/Altinn/altinn-platform/commit/a2fcb1301ce583a512cc7b1ccbf0a0d4d5029318)), closes [#4641](https://github.com/Altinn/altinn-platform/issues/4641)

## [0.16.0](https://github.com/Altinn/altinn-platform/compare/dis-pgsql-v0.15.3...dis-pgsql-v0.16.0) (2026-12-18)


### Features

* **dis-pgsql-operator:** create a backup instance for each prod DatabaseServer ([#4648](https://github.com/Altinn/altinn-platform/issues/4648)) ([22a86d3](https://github.com/Altinn/altinn-platform/commit/22a86d381c50a6b822da641022e28774e307dfcc))


### Bug Fixes

* **deps:** update golang builder images to 1.27.5 ([#4647](https://github.com/Altinn/altinn-platform/issues/4647)) ([14081f7](https://github.com/Altinn/altinn-platform/commit/14081f7a39c20e55b17892a72702599b399fcc8c))


### Dependency Updates

* update golang.org/x/net to v0.64.0 (GO-2026-7051) ([#4614](https://github.com/Altinn/altinn-platform/issues/4614)) ([5b4234b](https://github.com/Altinn/altinn-platform/commit/5b4234b07bf61863a9f3f62098d2b16c4d920fa4))
* update module go.opentelemetry.io/otel/sdk to v1.47.0 [security] ([#4444](https://github.com/Altinn/altinn-platform/issues/4444)) ([4e88bb4](https://github.com/Altinn/altinn-platform/commit/4e88bb4b45168b9537a513ea91bcd7f7c304eb2d))

## [0.15.3](https://github.com/Altinn/altinn-platform/compare/dis-pgsql-v0.15.2...dis-pgsql-v0.15.3) (2026-12-07)


### Bug Fixes

* **dis-pgsql-operator:** apply changed Entra object id to existing principals ([#4556](https://github.com/Altinn/altinn-platform/issues/4556)) ([bfef519](https://github.com/Altinn/altinn-platform/commit/bfef519f0ee87ae8681fe0b78f43e6e1fed0df2f))

## [0.15.2](https://github.com/Altinn/altinn-platform/compare/dis-pgsql-v0.15.1...dis-pgsql-v0.15.2) (2026-11-26)


### Bug Fixes

* **dis-pgsql:** create the debug access job only when the wanted debug access changes ([#4491](https://github.com/Altinn/altinn-platform/issues/4491)) ([5af6d1f](https://github.com/Altinn/altinn-platform/commit/5af6d1f256403c8f4f1f542e6ca3ffcae745b472))
* **dis-pgsql:** tolerate slow lease renewals ([#4492](https://github.com/Altinn/altinn-platform/issues/4492)) ([a548b0f](https://github.com/Altinn/altinn-platform/commit/a548b0f2db2d80e216906b0558bd2c0aab52906f))

## [0.15.1](https://github.com/Altinn/altinn-platform/compare/dis-pgsql-v0.15.0...dis-pgsql-v0.15.1) (2026-11-25)


### Bug Fixes

* **dis-pgsql:** create the access job only when the wanted access changes ([#4483](https://github.com/Altinn/altinn-platform/issues/4483)) ([78fac8d](https://github.com/Altinn/altinn-platform/commit/78fac8d66a8c62707bfbe32658bc4887c4ed8a86))

## [0.15.0](https://github.com/Altinn/altinn-platform/compare/dis-pgsql-v0.14.0...dis-pgsql-v0.15.0) (2026-11-11)


### Features

* **dis-pgsql:** create servers in the region of the DBs vnet ([#4424](https://github.com/Altinn/altinn-platform/issues/4424)) ([13447e4](https://github.com/Altinn/altinn-platform/commit/13447e444e3138e2ed5cb7420c46a18cc444c625))

## [0.14.0](https://github.com/Altinn/altinn-platform/compare/dis-pgsql-v0.13.2...dis-pgsql-v0.14.0) (2026-10-26)


### Features

* **dis-pgsql:** use Standard_D4ads_v5 for new prod servers ([#4305](https://github.com/Altinn/altinn-platform/issues/4305)) ([dd63629](https://github.com/Altinn/altinn-platform/commit/dd636299e4642558cbaa7d9890c754103cc233a1))

## [0.13.2](https://github.com/Altinn/altinn-platform/compare/dis-pgsql-v0.13.1...dis-pgsql-v0.13.2) (2026-10-23)


### Bug Fixes

* **deps:** update golang builder images to 1.27.3 ([#4291](https://github.com/Altinn/altinn-platform/issues/4291)) ([63918a5](https://github.com/Altinn/altinn-platform/commit/63918a5ef1b5c7f16e41a80180758319d2c768be))


### Dependency Updates

* **dis-pgsql:** kubebuilder update services/dis pgsql operator to 4.16.0 ([#4294](https://github.com/Altinn/altinn-platform/issues/4294)) ([7169ef3](https://github.com/Altinn/altinn-platform/commit/7169ef39ae72214c24477ce0c4a2d693660a7fc2))
* update dockerfile non-major dependencies ([#3929](https://github.com/Altinn/altinn-platform/issues/3929)) ([e1a185a](https://github.com/Altinn/altinn-platform/commit/e1a185a220861c8903395b93f048e48a3a5e212c))
* update github-actions non-major dependencies ([#3718](https://github.com/Altinn/altinn-platform/issues/3718)) ([90baeab](https://github.com/Altinn/altinn-platform/commit/90baeab00c1c07fa11d7708a8c0cd0863865f648))

## [0.13.1](https://github.com/Altinn/altinn-platform/compare/dis-pgsql-v0.13.0...dis-pgsql-v0.13.1) (2026-10-21)


### Bug Fixes

* **deps:** build Go images with golang 1.26.10 ([#4263](https://github.com/Altinn/altinn-platform/issues/4263)) ([de514a3](https://github.com/Altinn/altinn-platform/commit/de514a3cbf7593e42f20eafd4c221b3cc17e0087))
* **deps:** bump grpc, otel and x/net to clear Go security advisories ([#4259](https://github.com/Altinn/altinn-platform/issues/4259)) ([b68ed8b](https://github.com/Altinn/altinn-platform/commit/b68ed8b590bd721fd6f94cf8fbec3ae6c9f82717))
* **dis-pgsql-operator:** confirm child deletion with the API server during teardown ([#4104](https://github.com/Altinn/altinn-platform/issues/4104)) ([45faedc](https://github.com/Altinn/altinn-platform/commit/45faedcb54bb44647bb9e36dedd534a0c499ae82))

## [0.13.0](https://github.com/Altinn/altinn-platform/compare/dis-pgsql-v0.12.2...dis-pgsql-v0.13.0) (2026-09-17)


### Features

* **dis-operators:** apply RFC 0007 finops base tags to operator-created Azure resources ([#3856](https://github.com/Altinn/altinn-platform/issues/3856)) ([e4e3591](https://github.com/Altinn/altinn-platform/commit/e4e359128a002a3dbdc71dbd70c46146d4fdd04c))


### Bug Fixes

* **deps:** bump golang builder images to 1.26.6 to clear Trivy stdlib HIGH CVEs ([#3946](https://github.com/Altinn/altinn-platform/issues/3946)) ([579cc6d](https://github.com/Altinn/altinn-platform/commit/579cc6d05c1abe07709ed9742124d0585c23adb8))
* **deps:** bump x/crypto and grpc to clear Trivy HIGH CVEs ([#4069](https://github.com/Altinn/altinn-platform/issues/4069)) ([8856a27](https://github.com/Altinn/altinn-platform/commit/8856a27ea9bafd12edc2d90dc89cabf6b34e03ed))
* **deps:** remediate govulncheck + Trivy CVEs (grpc, x/text, Go 1.26.5) ([#3854](https://github.com/Altinn/altinn-platform/issues/3854)) ([2fb8b07](https://github.com/Altinn/altinn-platform/commit/2fb8b07d47d63b6ff8cc87cb415daf4e32d85dd9))
* **dis-pgsql-operator:** read subnets that carry addressPrefixes ([#4068](https://github.com/Altinn/altinn-platform/issues/4068)) ([1011514](https://github.com/Altinn/altinn-platform/commit/1011514e3fbc0b4a198b3b7bc98cd0437cba5417))

## [0.12.2](https://github.com/Altinn/altinn-platform/compare/dis-pgsql-v0.12.1...dis-pgsql-v0.12.2) (2026-07-07)


### Bug Fixes

* **dis-pgsql-operator:** preserve legacy FQDN-named private DNS zone CRs ([#3798](https://github.com/Altinn/altinn-platform/issues/3798)) ([b44d944](https://github.com/Altinn/altinn-platform/commit/b44d9444d82e2b31817052ea037320652277264a))

## [0.12.1](https://github.com/Altinn/altinn-platform/compare/dis-pgsql-v0.12.0...dis-pgsql-v0.12.1) (2026-07-03)


### Bug Fixes

* **dis-pgsql-operator:** persist status.resourceId on already-Ready servers ([#3795](https://github.com/Altinn/altinn-platform/issues/3795)) ([4d77729](https://github.com/Altinn/altinn-platform/commit/4d77729b860ec81e479852793a08ad0acbbc7f48))

## [0.12.0](https://github.com/Altinn/altinn-platform/compare/dis-pgsql-v0.11.1...dis-pgsql-v0.12.0) (2026-07-03)


### Features

* **dis-operators:** surface status.resourceId on DatabaseServer and ApplicationIdentity ([#3786](https://github.com/Altinn/altinn-platform/issues/3786)) ([68751c1](https://github.com/Altinn/altinn-platform/commit/68751c1160eb4df8df1302e50ce100c779fe8f58))
* **dis-pgsql-operator:** read-only debug access on dedicated servers ([#3782](https://github.com/Altinn/altinn-platform/issues/3782)) ([f5fa38e](https://github.com/Altinn/altinn-platform/commit/f5fa38e997b5c025ea5f9b56708fdd0aa38104ed))
* **dis-pgsql-operator:** read-only PostgreSQL debug access on dedicated servers ([#3784](https://github.com/Altinn/altinn-platform/issues/3784)) ([a5bf020](https://github.com/Altinn/altinn-platform/commit/a5bf02013b93b23eea187e3f3569632f5283eb7d))

## [0.11.1](https://github.com/Altinn/altinn-platform/compare/dis-pgsql-v0.11.0...dis-pgsql-v0.11.1) (2026-06-29)


### Bug Fixes

* **dis-pgsql-operator:** grant Owner CREATE on its database ([#3772](https://github.com/Altinn/altinn-platform/issues/3772)) ([1715a2f](https://github.com/Altinn/altinn-platform/commit/1715a2f8e01269128b5b88327b5183339d1ba6c8))

## [0.11.0](https://github.com/Altinn/altinn-platform/compare/dis-pgsql-v0.10.1...dis-pgsql-v0.11.0) (2026-06-29)


### Features

* **dis-pgsql:** suffix Flexible Server AzureName with --cluster-id ([#3758](https://github.com/Altinn/altinn-platform/issues/3758)) ([3ffdf8f](https://github.com/Altinn/altinn-platform/commit/3ffdf8f6f4773526461b91c4996033f73fd33ea9))


### Bug Fixes

* **dis-pgsql-operator:** bump golang.org/x/crypto + x/net for HIGH CVEs ([#3760](https://github.com/Altinn/altinn-platform/issues/3760)) ([ab6a31c](https://github.com/Altinn/altinn-platform/commit/ab6a31c8543dda56e5e5bea127853f644020e8b9))
* **dis-pgsql-operator:** decouple Private DNS zone CR name from Azure FQDN ([#3769](https://github.com/Altinn/altinn-platform/issues/3769)) ([50ea1a5](https://github.com/Altinn/altinn-platform/commit/50ea1a50b5e6d76b0d10d3ead83d1171c89f059c))

## [0.10.1](https://github.com/Altinn/altinn-platform/compare/dis-pgsql-v0.10.0...dis-pgsql-v0.10.1) (2026-06-18)


### Bug Fixes

* **dis-pgsql-operator:** order DatabaseServer teardown via finalizer to unstick DNS zone ([#3725](https://github.com/Altinn/altinn-platform/issues/3725)) ([55bf526](https://github.com/Altinn/altinn-platform/commit/55bf52629317c174d28678624d254d16b17accab))
* **dis-pgsql-operator:** pin e2e kubectl to a dedicated Kind kubeconfig ([#3720](https://github.com/Altinn/altinn-platform/issues/3720)) ([38ba150](https://github.com/Altinn/altinn-platform/commit/38ba150f2b86c2e2bd1a8e6cfc59fb840b78f8f6))
* **dis-pgsql-operator:** surface FlexibleServer errors on DatabaseServer status ([#3724](https://github.com/Altinn/altinn-platform/issues/3724)) ([22261d4](https://github.com/Altinn/altinn-platform/commit/22261d428efb405e0f1c71c1ec2f4f6141cb0b40))

## [0.10.0](https://github.com/Altinn/altinn-platform/compare/dis-pgsql-v0.9.0...dis-pgsql-v0.10.0) (2026-06-11)


### Features

* **dis-pgsql:** support direct service-principal access grants (servicePrincipal) ([#3676](https://github.com/Altinn/altinn-platform/issues/3676)) ([1b15c6d](https://github.com/Altinn/altinn-platform/commit/1b15c6dd823f8341ae3fe0b48f5d5e75b0cffe29))

## [0.9.0](https://github.com/Altinn/altinn-platform/compare/dis-pgsql-v0.8.3...dis-pgsql-v0.9.0) (2026-06-01)


### Features

* **dis-pgsql-operator:** publish connection ConfigMap per access principal ([#3621](https://github.com/Altinn/altinn-platform/issues/3621)) ([80379a0](https://github.com/Altinn/altinn-platform/commit/80379a043f1e9931f0a605930dbaf4062d55d149))

## [0.8.3](https://github.com/Altinn/altinn-platform/compare/dis-pgsql-v0.8.2...dis-pgsql-v0.8.3) (2026-05-31)


### Bug Fixes

* **dis-pgsql-operator:** never revoke the connecting admin from managed roles ([#3612](https://github.com/Altinn/altinn-platform/issues/3612)) ([7b47c35](https://github.com/Altinn/altinn-platform/commit/7b47c35537af9ab2682ceb48b6258742c325ed83))

## [0.8.2](https://github.com/Altinn/altinn-platform/compare/dis-pgsql-v0.8.1...dis-pgsql-v0.8.2) (2026-05-29)


### Bug Fixes

* **dis-pgsql-operator:** create Entra principals on postgres maintenance db ([#3610](https://github.com/Altinn/altinn-platform/issues/3610)) ([7f946d5](https://github.com/Altinn/altinn-platform/commit/7f946d50b209fefb74a249f86bfec738cda6ecea))

## [0.8.1](https://github.com/Altinn/altinn-platform/compare/dis-pgsql-v0.8.0...dis-pgsql-v0.8.1) (2026-05-29)


### Bug Fixes

* **dis-pgsql-operator:** skip PgBouncer params on Burstable tier ([#3606](https://github.com/Altinn/altinn-platform/issues/3606)) ([522d5ae](https://github.com/Altinn/altinn-platform/commit/522d5ae31a975f076eefdbe0a3ababe05840eca8))

## [0.8.0](https://github.com/Altinn/altinn-platform/compare/dis-pgsql-v0.7.6...dis-pgsql-v0.8.0) (2026-05-28)


### Features

* **dis-pgsql:** role-based Database access via principals list ([#3591](https://github.com/Altinn/altinn-platform/issues/3591)) ([cc3725e](https://github.com/Altinn/altinn-platform/commit/cc3725e2a83aeb476d5a1c2f1774b14f286aaf11))

## [0.7.6](https://github.com/Altinn/altinn-platform/compare/dis-pgsql-v0.7.5...dis-pgsql-v0.7.6) (2026-05-26)


### Bug Fixes

* **dis-pgsql-operator:** remove unused armnetwork/v9 direct dependency ([#3580](https://github.com/Altinn/altinn-platform/issues/3580)) ([ecde3ee](https://github.com/Altinn/altinn-platform/commit/ecde3ee6437f969e871b19f57ccf64c4f1126e88))

## [0.7.5](https://github.com/Altinn/altinn-platform/compare/dis-pgsql-v0.7.4...dis-pgsql-v0.7.5) (2026-05-26)


### Dependency Updates

* update github-actions non-major dependencies ([#3528](https://github.com/Altinn/altinn-platform/issues/3528)) ([a48285f](https://github.com/Altinn/altinn-platform/commit/a48285ff1a562e67cc4ddc4ff1b958d4f01ea426))
* update module github.com/azure/azure-sdk-for-go/sdk/resourcemanager/network/armnetwork/v7 to v9 ([#3566](https://github.com/Altinn/altinn-platform/issues/3566)) ([b3a8263](https://github.com/Altinn/altinn-platform/commit/b3a82638b651eeaa9978018554a62170aea682b5))
* update module github.com/pashagolub/pgxmock/v4 to v5 ([#3568](https://github.com/Altinn/altinn-platform/issues/3568)) ([87cd561](https://github.com/Altinn/altinn-platform/commit/87cd5618efaaf00ddfc24de74d2ecf363e841eaf))

## [0.7.4](https://github.com/Altinn/altinn-platform/compare/dis-pgsql-v0.7.3...dis-pgsql-v0.7.4) (2026-05-26)


### Bug Fixes

* **dis-pgsql-operator:** remove unused pgxmock/v5 dependency ([#3557](https://github.com/Altinn/altinn-platform/issues/3557)) ([2262a91](https://github.com/Altinn/altinn-platform/commit/2262a918270e39c9146b30f48ac6b42d1aea0fa7))

## [0.7.3](https://github.com/Altinn/altinn-platform/compare/dis-pgsql-v0.7.2...dis-pgsql-v0.7.3) (2026-05-22)


### Dependency Updates

* update github.com/altinn/altinn-platform/services/dis-identity-operator digest to 5189c1d ([#3515](https://github.com/Altinn/altinn-platform/issues/3515)) ([99ceb5a](https://github.com/Altinn/altinn-platform/commit/99ceb5ab342c27f15317ba894b82701a38c329a3))
* update module github.com/azure/azure-sdk-for-go/sdk/resourcemanager/network/armnetwork/v7 to v9 ([#3537](https://github.com/Altinn/altinn-platform/issues/3537)) ([2bceb33](https://github.com/Altinn/altinn-platform/commit/2bceb335950b6d3520b7d8931653b963c191c93e))
* update module github.com/pashagolub/pgxmock/v4 to v5 ([#3540](https://github.com/Altinn/altinn-platform/issues/3540)) ([b949424](https://github.com/Altinn/altinn-platform/commit/b9494246ca59287eed4c5480e173a32019f1e489))

## [0.7.2](https://github.com/Altinn/altinn-platform/compare/dis-pgsql-v0.7.1...dis-pgsql-v0.7.2) (2026-05-22)


### Dependency Updates

* update gomod non-major dependencies ([#3024](https://github.com/Altinn/altinn-platform/issues/3024)) ([0cd0452](https://github.com/Altinn/altinn-platform/commit/0cd0452c9083e202fca6a9fd4a047d5e364cd587))

## [0.7.1](https://github.com/Altinn/altinn-platform/compare/dis-pgsql-v0.7.0...dis-pgsql-v0.7.1) (2026-05-22)


### Dependency Updates

* update gcr.io/distroless/static:nonroot docker digest to 963fa6c ([#3466](https://github.com/Altinn/altinn-platform/issues/3466)) ([a17762f](https://github.com/Altinn/altinn-platform/commit/a17762f295ad24e80eefe0f78f19696d56af0a92))

## [0.7.0](https://github.com/Altinn/altinn-platform/compare/dis-pgsql-v0.6.0...dis-pgsql-v0.7.0) (2026-05-22)


### Features

* **dis-pgsql:** introduce DatabaseServer API ([#3493](https://github.com/Altinn/altinn-platform/issues/3493)) ([2eb571c](https://github.com/Altinn/altinn-platform/commit/2eb571c3e60d6824bbc1e3999aa1188c50bda8af))
* **dis-pgsql:** move access provisioning to LogicalDatabase ([#3481](https://github.com/Altinn/altinn-platform/issues/3481)) ([faea70d](https://github.com/Altinn/altinn-platform/commit/faea70de2220465a47382673d31abebc6ba4ff23))
* **dis-pgsql:** rename LogicalDatabase API to Database ([#3494](https://github.com/Altinn/altinn-platform/issues/3494)) ([bb5e81b](https://github.com/Altinn/altinn-platform/commit/bb5e81b222d6b96c272ba7101b696f86fd2707ad))
* **dis-pgsql:** use explicit database names ([#3474](https://github.com/Altinn/altinn-platform/issues/3474)) ([1761b6b](https://github.com/Altinn/altinn-platform/commit/1761b6b6fd4e7a9f9b1979641e1671f27ad1c7d5))


### Dependency Updates

* update gcr.io/distroless/static:nonroot docker digest to e3f9456 ([#3283](https://github.com/Altinn/altinn-platform/issues/3283)) ([dd7b157](https://github.com/Altinn/altinn-platform/commit/dd7b1578787e084472d1e5b5c6ed8a241afd6cdd))

## [0.6.0](https://github.com/Altinn/altinn-platform/compare/dis-pgsql-v0.5.3...dis-pgsql-v0.6.0) (2026-05-07)


### Features

* **dis-pgsql:** add LogicalDatabase API validation ([#3425](https://github.com/Altinn/altinn-platform/issues/3425)) ([0098d66](https://github.com/Altinn/altinn-platform/commit/0098d6638fcaeb8cf52dfa6327106bcddacf8d14))
* **dis-pgsql:** add shared database mode ([#3421](https://github.com/Altinn/altinn-platform/issues/3421)) ([bb9a4a4](https://github.com/Altinn/altinn-platform/commit/bb9a4a488bfbf7de0fefbb57002e8b7c90717478))
* **dis-pgsql:** create logical databases  ([#3430](https://github.com/Altinn/altinn-platform/issues/3430)) ([012d820](https://github.com/Altinn/altinn-platform/commit/012d8205ebe0d9207a84e8ac8d586cb2ef83ac1a))
* **dis-pgsql:** provision logical database access ([#3437](https://github.com/Altinn/altinn-platform/issues/3437)) ([2a7e8af](https://github.com/Altinn/altinn-platform/commit/2a7e8afdd21e49b87a5e10c841cf3fdfa224eb74))


### Dependency Updates

* update github-actions non-major dependencies ([#3018](https://github.com/Altinn/altinn-platform/issues/3018)) ([100ab8d](https://github.com/Altinn/altinn-platform/commit/100ab8d5d0b9f413983c4b6ca7b5baac6afe51ed))
* update golangci/golangci-lint-action action to v9 ([#3378](https://github.com/Altinn/altinn-platform/issues/3378)) ([7184911](https://github.com/Altinn/altinn-platform/commit/7184911a4fb241f65d7917f3bd04383d6f9aa38f))

## [0.5.3](https://github.com/Altinn/altinn-platform/compare/dis-pgsql-v0.5.2...dis-pgsql-v0.5.3) (2026-04-24)


### Bug Fixes

* **dis-pgsql:** update pgx and fix vulns ([#3359](https://github.com/Altinn/altinn-platform/issues/3359)) ([56f5219](https://github.com/Altinn/altinn-platform/commit/56f5219bdcced1576dff0289739a7b5feb826aec))

## [0.5.2](https://github.com/Altinn/altinn-platform/compare/dis-pgsql-v0.5.1...dis-pgsql-v0.5.2) (2026-03-25)


### Dependency Updates

* bump grpc-GO to 1.79.3 ([#3269](https://github.com/Altinn/altinn-platform/issues/3269)) ([9166356](https://github.com/Altinn/altinn-platform/commit/916635673abdde61b55ebb24addd51ff4b159f85))
* kubebuilder update services/dis pgsql operator to 4.11.1 ([#3255](https://github.com/Altinn/altinn-platform/issues/3255)) ([9bfa8d4](https://github.com/Altinn/altinn-platform/commit/9bfa8d48fef346a3736d23ff5db1bc910fa1785d))

## [0.5.1](https://github.com/Altinn/altinn-platform/compare/dis-pgsql-v0.5.0...dis-pgsql-v0.5.1) (2026-02-27)


### Bug Fixes

* **dis-pgsql:** reconcile existent pdvnet links ([#3178](https://github.com/Altinn/altinn-platform/issues/3178)) ([56eb60d](https://github.com/Altinn/altinn-platform/commit/56eb60da28d3758e2b9d7f519087097aa9591457))

## [0.5.0](https://github.com/Altinn/altinn-platform/compare/dis-pgsql-v0.4.0...dis-pgsql-v0.5.0) (2026-02-26)


### Features

* **dis-pgsql:** enable server parms in spec ([#3167](https://github.com/Altinn/altinn-platform/issues/3167)) ([448293d](https://github.com/Altinn/altinn-platform/commit/448293d3f09b380576d51ef98cafcdc92a43d9b3))


### Dependency Updates

* update gcr.io/distroless/static:nonroot docker digest to 0376b51 ([#3131](https://github.com/Altinn/altinn-platform/issues/3131)) ([4b1a7bf](https://github.com/Altinn/altinn-platform/commit/4b1a7bff67199a92ebc3ca9506eef388e0b5062d))

## [0.4.0](https://github.com/Altinn/altinn-platform/compare/dis-pgsql-v0.3.0...dis-pgsql-v0.4.0) (2026-02-25)


### Features

* **dis-pgsql:** enable ha on spec ([#3143](https://github.com/Altinn/altinn-platform/issues/3143)) ([295a3ed](https://github.com/Altinn/altinn-platform/commit/295a3ed12f8a08e415f2da0bff8af70c5dc79909))

## [0.3.0](https://github.com/Altinn/altinn-platform/compare/dis-pgsql-v0.2.0...dis-pgsql-v0.3.0) (2026-02-20)


### Features

* **dis-pgsql:** enable backupRetentionDays in the spec ([#3128](https://github.com/Altinn/altinn-platform/issues/3128)) ([ead9527](https://github.com/Altinn/altinn-platform/commit/ead95275e6e468d5f6ab3ddaa1ce32d16d675573))

## [0.2.0](https://github.com/Altinn/altinn-platform/compare/dis-pgsql-v0.1.1...dis-pgsql-v0.2.0) (2026-02-19)


### Features

* **dis-pgsql-operator:** add private dns zone management ([#2767](https://github.com/Altinn/altinn-platform/issues/2767)) ([6c47038](https://github.com/Altinn/altinn-platform/commit/6c47038e4e97ab367ef698e8fa26847def5aac61))
* **dis-pgsql-operator:** create a flexible server when requested ([#2924](https://github.com/Altinn/altinn-platform/issues/2924)) ([ae7c7f9](https://github.com/Altinn/altinn-platform/commit/ae7c7f9479748c42f7e5a84f1cc66fed2aadcc7e))
* **dis-pgsql:** accept dis app identities for users ([#3107](https://github.com/Altinn/altinn-platform/issues/3107)) ([ad8a7f6](https://github.com/Altinn/altinn-platform/commit/ad8a7f61fe1dea98b64d6aaac95ad850ca35868c))
* **dis-pgsql:** add skeleton for dis-pgsql-operator ([#2561](https://github.com/Altinn/altinn-platform/issues/2561)) ([e7e0d3a](https://github.com/Altinn/altinn-platform/commit/e7e0d3a64ae119eee994a2bf6437ffb2c40b5a11))
* **dis-pgsql:** add user to db ([#3104](https://github.com/Altinn/altinn-platform/issues/3104)) ([656cf60](https://github.com/Altinn/altinn-platform/commit/656cf60551033b9b85e5d1fd74a4f58c2a3e4d42))
* **dis-pgsql:** enable db extensions ([#3112](https://github.com/Altinn/altinn-platform/issues/3112)) ([ea1d467](https://github.com/Altinn/altinn-platform/commit/ea1d4674dff9b58973a73e09ae94901409874c3d))
* **dis-pgsql:** support storage spec ([#3110](https://github.com/Altinn/altinn-platform/issues/3110)) ([8c02e8b](https://github.com/Altinn/altinn-platform/commit/8c02e8bf45f7d986b383860799cc90ad750add3e))
* **dis-pgsql:** use workload identity and fix aks vnet role ([#3036](https://github.com/Altinn/altinn-platform/issues/3036)) ([a62dcb2](https://github.com/Altinn/altinn-platform/commit/a62dcb26346f22c00aadee4f46e743ebdd972daa))
* **dis-psql-operator:** add subnet management ([#2628](https://github.com/Altinn/altinn-platform/issues/2628)) ([82cd4e6](https://github.com/Altinn/altinn-platform/commit/82cd4e6ee1b5bed1b6af124b6f6c48b7ba378032))


### Bug Fixes

* **dis-pgsql-operator:** reference armID in private dns zone owner ([#2801](https://github.com/Altinn/altinn-platform/issues/2801)) ([c6f3cbc](https://github.com/Altinn/altinn-platform/commit/c6f3cbcbd8785d99f36521f451f679f7f5c35312))
* **dis-pgsql:** use ARMid instead of rgName for ownership of a db ([#3016](https://github.com/Altinn/altinn-platform/issues/3016)) ([2dbcb69](https://github.com/Altinn/altinn-platform/commit/2dbcb698ae59af0bb04551fb64dd24fdee601fa1))


### Dependency Updates

* update actions/checkout action to v6 ([#2703](https://github.com/Altinn/altinn-platform/issues/2703)) ([6ec1140](https://github.com/Altinn/altinn-platform/commit/6ec11408ee1ef3a753f645043b66ee40d428939f))
* update actions/checkout action to v6.0.1 ([#2750](https://github.com/Altinn/altinn-platform/issues/2750)) ([874104f](https://github.com/Altinn/altinn-platform/commit/874104ffa4f75053f0abcfd3fe5b711ed8fb10b4))
* update actions/setup-go action to v6 ([#2704](https://github.com/Altinn/altinn-platform/issues/2704)) ([8f6502f](https://github.com/Altinn/altinn-platform/commit/8f6502ffd3ecd830ffbd266525c9daaca4a6bd30))
* update dockerfile non-major dependencies ([#3050](https://github.com/Altinn/altinn-platform/issues/3050)) ([78f0a74](https://github.com/Altinn/altinn-platform/commit/78f0a74ec0d91f22fb0802156931a654c3ef57cf))
* update gcr.io/distroless/static:nonroot docker digest to 2b7c93f ([#2749](https://github.com/Altinn/altinn-platform/issues/2749)) ([9bece8c](https://github.com/Altinn/altinn-platform/commit/9bece8c2bba210de92be2b411a42a26f9a181980))
* update gcr.io/distroless/static:nonroot docker digest to cba10d7 ([#2893](https://github.com/Altinn/altinn-platform/issues/2893)) ([bcd4db3](https://github.com/Altinn/altinn-platform/commit/bcd4db3d5d60b35a78ff113bf030920c573afde7))
* update golang:1.25 docker digest to 20b91ed ([#2696](https://github.com/Altinn/altinn-platform/issues/2696)) ([346b0e0](https://github.com/Altinn/altinn-platform/commit/346b0e087a448593e696403ab5c2d525ae7bcea4))
* update golang:1.25 docker digest to ce63a16 ([#2809](https://github.com/Altinn/altinn-platform/issues/2809)) ([06416ea](https://github.com/Altinn/altinn-platform/commit/06416ea20794621f0131dcb8c7cd9cdf6c899fd6))

- Feature Name: move_dis_code_to_dis_way
- Title: Move the DIS code to the dis-way organisation
- Start Date: 2026-12-08
- RFC PR: [altinn/altinn-platform#4570](https://github.com/altinn/altinn-platform/pull/4570)
- Github Issue: None yet (related: [Altinn/altinn-platform#4434](https://github.com/Altinn/altinn-platform/issues/4434))
- Product/Category: DIS
- State: **REVIEW** (possible states are: **REVIEW**, **ACCEPTED** and **REJECTED**)

# Summary
[summary]: #summary

This RFC moves the DIS platform code from this repository to public repositories in the `dis-way` organisation. This repository keeps the parts that operate the Altinn GitHub organisation and the Altinn products. The team deletes the duplicates and the dead code. The RFC gives a verdict for each part of this repository: move, merge, keep or delete.

# Motivation
[motivation]: #motivation

The team has two rules:

- A repository is public unless it cannot be public.
- DIS code lives in the `dis-way` organisation.

This repository is already public. Its operator images are available without a login. The reason for this RFC is therefore ownership and duplication, not visibility.

Today the DIS code is in two organisations:

- Ten actions exist in this repository and in [`dis-way/actions`](https://github.com/dis-way/actions). The two copies of each action differ.
- Eight Terraform modules exist in this repository and in [`dis-way/terraform-azurerm-dis-modules`](https://github.com/dis-way/terraform-azurerm-dis-modules). The two copies of each module differ.
- Repositories outside the Altinn organisation already use the code in this repository.

A correction in one copy does not reach the users of the other copy. A contributor does not know which copy to use for new work.

The expected outcome:

- Each DIS part has one copy, in the `dis-way` organisation.
- This repository contains only the parts that operate the Altinn GitHub organisation and the Altinn products.
- A product team finds all DIS actions, modules and operators in one organisation.

# Guide-level explanation
[guide-level-explanation]: #guide-level-explanation

## The rule

Three statements decide where a part lives:

1. DIS platform code that a product team can use lives in the `dis-way` organisation.
2. A part that operates the Altinn GitHub organisation or an Altinn product stays in this repository.
3. The team deletes a duplicate and a part that has no user.

Examples of the second statement are the self-hosted runners, the publishing identities, the k6 platform and the issue tracker.

## The verdicts

This RFC uses four verdicts:

| Verdict | Meaning |
|---|---|
| Move | The part exists only in this repository. It goes to the `dis-way` organisation. |
| Merge | The part exists in the two organisations. The `dis-way` copy gets the differences, and the copy in this repository goes away. |
| Keep | The part stays in this repository. |
| Delete | The part has no user, or its users change to another part first. |

`<new operators repository>` is a placeholder for one new public repository in the `dis-way` organisation. This repository does not exist yet. Its name is an unresolved question. The text of this RFC calls it "the new operators repository".

## The status of the parts that move

This table has one row for each part that this RFC moves or merges into the `dis-way` organisation. The team updates the table while the work continues.

The columns have these meanings:

- "Evaluated by team" tells if the team has evaluated the part. The team sets "Yes" in the review.
- "Will move" is "Proposed" until the team sets "Yes" or "No" in the review.
- "Moved" tells if the part is in its destination and is not in this repository.

| Part | Destination | Evaluated by team | Will move | Moved |
|---|---|---|---|---|
| `actions/flux/trigger-reconcile` | `dis-way/actions` | No | Proposed | No |
| `actions/flux/read-reconciliation-result` | `dis-way/actions` | No | Proposed | No |
| `actions/flux/verify-syncroot` | `dis-way/actions` | No | Proposed | No |
| `actions/flux/setup-flux-acr` | `dis-way/actions` | No | Proposed | No |
| `actions/flux/build-push-image` | `dis-way/actions` | No | Proposed | No |
| `actions/flux/retag-image` | `dis-way/actions` | No | Proposed | No |
| `actions/terraform/apply` | `dis-way/actions` | No | Proposed | No |
| `actions/terraform/apply-only` | `dis-way/actions` | No | Proposed | No |
| `actions/terraform/azure-app-token` | `dis-way/actions` | No | Proposed | No |
| `actions/terraform/init` | `dis-way/actions` | No | Proposed | No |
| `actions/terraform/plan` | `dis-way/actions` | No | Proposed | No |
| `actions/terraform/plan-only` | `dis-way/actions` | No | Proposed | No |
| `actions/terraform/write-terraform-summary` | `dis-way/actions` | No | Proposed | No |
| `services/dis-identity-operator` | `<new operators repository>` | No | Proposed | No |
| `services/dis-pgsql-operator` | `<new operators repository>` | No | Proposed | No |
| `services/dis-vault-operator` | `<new operators repository>` | No | Proposed | No |
| `services/dis-cache-operator` | `<new operators repository>` | No | Proposed | No |
| `services/dis-messaging-operator` | `<new operators repository>` | No | Proposed | No |
| `services/dis-slo-operator` | `<new operators repository>` | No | Proposed | No |
| `services/dis-common` | `<new operators repository>` | No | Proposed | No |
| `services/lakmus` | `<new operators repository>` | No | Proposed | No |
| `services/dis-console` | `<new operators repository>` | No | Proposed | No |
| `services/dis-console-ui` | `<new operators repository>` | No | Proposed | No |
| `services/dis-messaging-canary` | `<new operators repository>` | No | Proposed | No |
| `deploy/common` | `<new operators repository>` | No | Proposed | No |
| `deploy/admin` | `<new operators repository>` | No | Proposed | No |
| `deploy/templates` | `<new operators repository>` | No | Proposed | No |
| `infrastructure/modules/syncroot-github-repo` | `dis-way/terraform-azurerm-dis-modules` | No | Proposed | No |
| `infrastructure/images/default-syncroot` | With the `syncroot-github-repo` module | No | Proposed | No |
| `rfcs/` | Not decided | No | Proposed | No |

The first three actions in the table exist only in this repository, and their verdict is move. The verdict of the other ten actions is merge. The verdict of all other rows is move. `rfcs/` moves as the last step.

## The parts that stay or go away

| Part | Verdict | Remark |
|---|---|---|
| `actions/generate-k6-manifests` | Keep | It is a part of the k6 platform. |
| `actions/terraform/test` | Follows the Terraform actions | It is the Terraform test project for the plan action and the apply action. |
| `services/dis-apim-operator` | Keep | It stays until RFC 0015 removes it. |
| Module `gh-runners` | Keep | It operates the runners of the Altinn organisation. |
| Module `aks` | Delete | A counterpart is in `dis-way/terraform-azurerm-dis-modules`. |
| Module `aks-resources` | Delete | A counterpart is in `dis-way/terraform-azurerm-dis-modules`. |
| Module `apim` | Delete | A counterpart is in `dis-way/terraform-azurerm-dis-modules`. |
| Module `azure-service-operator` | Delete | A counterpart is in `dis-way/terraform-azurerm-dis-modules`. |
| Module `dns-child-zone` | Delete | Its one user changes to the counterpart first. |
| Module `observability` | Delete | Its one user changes to the counterpart first. |
| Module `postgresql-vnet-subnets` | Delete | Its one user changes to the counterpart first. |
| Module `dis-apim-operator` | Delete | Its one user changes to the counterpart first. |
| Module `grafana` | Not decided | See the unresolved questions. |
| Stack `infrastructure/syncroots` | Keep | It operates the Altinn products. |
| Stack `infrastructure/gh-runners` | Keep | It operates the runners of the Altinn organisation. |
| Stack `infrastructure/products` | Keep | It operates the Altinn products. |
| Stack `adminservices-test/altinn-apim-test-rg` | Keep | It is the test API Management for `dis-apim-operator`. RFC 0015 removes it. |
| Stack `adminservices-test/altinn-monitor-test-rg` | Not decided | See the unresolved questions. |
| Stack `adminservices-test/k6tests-rg` | Delete | All its content is commented out. |
| Images `gh-runner`, `azure-devops-agent`, `terraform-azure-devops-agent`, `k6-action`, `k6-image` | Keep | They operate the Altinn organisation and the k6 platform. |
| `tools/disctl` | Delete | It has no commit from a person in 2026. Its last release tag is from 2024. |
| Issues, the project board, the issue templates, Discussions | Keep | GitHub moves an issue only between repositories of one organisation. |

## What a product team notices

- The actions have a new address. A workflow that uses `Altinn/altinn-platform/actions/...` changes to `dis-way/actions/...`.
- A workflow that pins an action to a commit continues to work. The commit stays in this repository.
- The old action folders stay in this repository as deprecated folders until the callers change. A deprecated folder gets no new function.
- The operator images have a new path. The team changes the image paths in `dis-way/gitops-manifests`. A product team changes nothing for the operators.
- The kinds that the operators serve do not change. A manifest of a product team stays valid.

Example of a workflow step before the change:

```yaml
- uses: Altinn/altinn-platform/actions/flux/build-push-image@<commit>
```

The same step after the change:

```yaml
- uses: dis-way/actions/flux/build-push-image@<commit>
```

## What a contributor notices

- A contributor opens a pull request for a DIS action, module or operator in the `dis-way` organisation.
- A contributor opens a pull request in this repository for the runners, the syncroot stacks, the products stack and the k6 platform.
- The issues stay in this repository. GitHub moves an issue only between repositories of one organisation.

# Reference-level explanation
[reference-level-explanation]: #reference-level-explanation

## Actions

Callers pin an action to a commit. A move therefore does not stop a workflow on the day of the move. Renovate updates the pins. For this reason the old folders stay as deprecated folders until all callers use the new address.

Three flux actions exist only in this repository: `trigger-reconcile`, `read-reconciliation-result` and `verify-syncroot`. The team copies these actions to `dis-way/actions`.

`actions/terraform/test` is not an action. It is the Terraform test project that `.github/workflows/terraform-actions-test.yml` uses to test plan and apply. Its verdict is: it follows the Terraform actions.

Three flux actions and seven Terraform actions exist in the two organisations. Each organisation has callers of its own copy. The team merges each pair into the `dis-way` copy.

The Terraform actions are the difficult part:

- The two copies have different inputs.
- The two copies use a different layout for the Terraform state.
- The copy in this repository has an allowlist for the log level. The `dis-way` copy does not have it.
- The copy in this repository has a checksum of the plan. The `dis-way` copy does not have it.

The merged Terraform actions must contain the allowlist for the log level and the checksum of the plan. A caller that changes copy must not get a new state location without a state migration.

`generate-k6-manifests` stays. It is a part of the k6 platform, and only `altinn-platform-validation-tests` calls it.

## The new operators repository

### Why one repository

The operators depend on each other:

- `dis-pgsql-operator`, `dis-vault-operator` and `dis-messaging-operator` import the Application Programming Interface (API) types of `dis-identity-operator`.
- `dis-common` and `dis-identity-operator` depend on each other.
- Nine units share one file, `Makefile.common`.

One repository keeps these dependencies in one commit. A change to the identity types and its users is then one pull request.

`dis-apim-operator` stays in this repository. RFC 0015 removes it together with API Management. It still runs on six core clusters.

### Image paths

The GitHub container registry builds an image path from the organisation and the repository: `ghcr.io/<organisation>/<repository>/<image>`. The image paths therefore change when the code moves. No configuration is necessary for this change.

Six packages in `dis-way/gitops-manifests` pin the old image path. The team changes these six packages to the new path. The cache rule `ghcr.io/*` in the Altinn container registry also covers the new path.

### Registry push identity

The workflows in this repository push to the Altinn container registry with one managed identity. A federated credential binds this identity to the repository `Altinn/altinn-platform`. The private `adminservices` repository holds this configuration.

The new operators repository cannot use this credential. The team must add a credential for the new operators repository in `adminservices` before the first build.

### Go import paths

The Go code has approximately 285 import strings that start with `github.com/Altinn/altinn-platform/services/`. No code outside this repository imports these packages. The team changes all import strings in the same pull request that adds the code to the new operators repository.

### The `repository` tag

`dis-common` puts a `repository` tag on each Azure resource that the operators create. The value of the tag is the address of this repository. The value must change to the address of the new operators repository.

### Runners

The lint jobs and the test jobs of the operators run on the self-hosted runners of the Altinn organisation. These runners serve the Altinn organisation. The new operators repository must use a different runner. The selection of the runner is an unresolved question.

### Rollout

The team moves one operator at a time through the Flux rings:

1. Build the operator image from the new operators repository.
2. Change the image path of that operator in `dis-way/gitops-manifests`.
3. Let the change go through each ring.
4. Monitor the operator in each ring before the change goes to the subsequent ring.
5. Delete the operator from this repository after the last ring is correct.

The old image stays in the registry. A rollback is a change of the image path back to the old path.

## The `deploy/` folder

`deploy/` contains the syncroots of the team. The folder gets its publishing identity from the Altinn syncroot configuration, in the entry `dis`. This configuration only covers repositories in the Altinn organisation.

When `deploy/` moves, it needs a publishing identity that covers the new operators repository. The implementation must supply this identity before `deploy/` moves.

## Terraform modules

Issue [#4434](https://github.com/Altinn/altinn-platform/issues/4434) already contains the plan for the modules. This RFC uses that plan and adds the verdicts.

| Module | Verdict | Reason |
|---|---|---|
| `aks`, `aks-resources`, `apim`, `azure-service-operator` | Delete | A counterpart exists, and the search found no user. |
| `dns-child-zone`, `observability`, `postgresql-vnet-subnets`, `dis-apim-operator` | Delete after the user changes | `adminservices` is the only user, in nine files in its test and production configuration. |
| `syncroot-github-repo` | Move | This repository and `digdir/dis-syncroots` use it. `adminservices` has a third copy that a person made manually. |
| `gh-runners` | Keep | It operates the runners of the Altinn organisation. |
| `grafana` | Not decided | The search found no user on GitHub. |

## Why the Terraform stacks stay

The stacks in `infrastructure/` operate the Altinn organisation:

- `infrastructure/syncroots` serves 26 products in 16 Altinn repositories.
- `infrastructure/gh-runners` serves 14 Altinn repositories.

There is also a technical reason. Each stack keeps its state in one storage account. The key of each state starts with `github.com/altinn/altinn-platform/`. `infrastructure/products` permits writes only below that prefix.

A stack that moves therefore needs a state migration and a new identity. The stacks give no advantage to a product team in a different organisation. The cost is thus larger than the benefit, and the stacks stay.

## Order of work

1. Resolve the unresolved questions that this RFC must resolve before the merge.
2. Copy the three flux actions that exist only in this repository to `dis-way/actions`.
3. Merge the three flux actions that exist in the two organisations into `dis-way/actions`.
4. Merge the seven Terraform actions into `dis-way/actions`. Include the allowlist for the log level and the checksum of the plan.
5. Mark the old action folders in this repository as deprecated.
6. Change the callers to `dis-way/actions`. Delete each old action folder when it has no caller.
7. Delete the four modules that have no user.
8. Change `adminservices` to the counterparts of the four modules that it uses. Then delete these modules.
9. Move the `syncroot-github-repo` module and the `default-syncroot` image.
10. Create the new operators repository. Add its registry credential in `adminservices`.
11. Add the operators, `dis-common`, `lakmus`, `dis-console`, `dis-console-ui` and `dis-messaging-canary` to the new operators repository. Keep the commit history.
12. Change the Go import strings, the `repository` tag and the runner in the new operators repository.
13. Move each operator through the Flux rings as the rollout section describes.
14. Move `deploy/` with a new publishing identity.
15. Delete `tools/disctl` and `adminservices-test/k6tests-rg`.
16. Move `rfcs/` as the last step.

Steps 2 to 9 and step 15 do not depend on the new operators repository. The team can do them in parallel with steps 10 to 14.

## Corner cases

- A caller pins a deleted action folder. The pin continues to work, because the commit stays in this repository. Renovate finds no newer commit for that folder.
- An operator runs from the old image path in one ring and from the new image path in a different ring. This is correct during the rollout. The two images come from the same source code.
- `dis-apim-operator` stays, but its dependencies move. The implementation must make sure that `dis-apim-operator` still builds in this repository.

# Drawbacks
[drawbacks]: #drawbacks

- The move is work that gives no new function to a product team.
- Each caller of an action must change its workflow files.
- During the work the DIS code is in two places, and the deprecated folders must stay correct.
- The registry credential and the publishing identity need changes in the private `adminservices` repository.
- The issues stay in this repository. A pull request in the `dis-way` organisation then refers to an issue in a different organisation.
- The commit history of this repository shows less of the DIS work after the move.
- A change that touches an operator and a stack that stays becomes two pull requests in two organisations.

# Rationale and alternatives
[rationale-and-alternatives]: #rationale-and-alternatives

This design moves each part to the place where its users and its duplicates already are. `dis-way/actions` and `dis-way/terraform-azurerm-dis-modules` exist and have users. The design adds one repository, not many.

## Alternative: transfer the whole repository

GitHub can transfer this repository to the `dis-way` organisation. GitHub then redirects the old address.

We do not select this alternative for these reasons:

- The parts that operate the Altinn organisation move too. The runners, the syncroot stacks and the products stack belong to the Altinn organisation.
- Each Terraform stack needs a state migration and a new identity.
- The transfer does not remove the duplicates. The actions and the modules stay in two repositories.

## Alternative: one repository for each operator

Each operator gets its own repository. The placeholder `dis-way/pgsql-operator` exists for this layout.

We do not select this alternative for these reasons:

- Three operators import the API types of `dis-identity-operator`. A change to these types becomes a sequence of releases across repositories.
- `dis-common` and `dis-identity-operator` depend on each other. Two repositories cannot release such a pair in one step.
- Nine units share `Makefile.common`. Each repository then needs a copy of it, and the copies start to differ.

This alternative is an unresolved question, because the team makes the decision in the review.

## Alternative: do nothing

The cost of no change:

- Ten actions and eight modules stay in two organisations, and the copies continue to differ.
- A correction reaches only the users of one copy.
- The rule that DIS code lives in the `dis-way` organisation stays unapplied for the operators.

# Prior art
[prior-art]: #prior-art

- [`dis-way/terraform-azurerm-dis-modules`](https://github.com/dis-way/terraform-azurerm-dis-modules) is a public repository with the shared DIS Terraform modules. New module work occurs there.
- [`dis-way/actions`](https://github.com/dis-way/actions) contains three flux actions and seven Terraform actions. The same ten actions stayed in this repository, and the two copies now differ. This RFC deletes the source after each move, to prevent the same result.
- Issue [#4434](https://github.com/Altinn/altinn-platform/issues/4434) plans the removal of the duplicated Terraform modules. It uses the same sequence: change the users, mark the module as deprecated, then delete it.

# Unresolved questions
[unresolved-questions]: #unresolved-questions

The RFC process must resolve these questions before the merge:

- Is there one operators repository, or one repository for each operator?
- What is the name of the new operators repository?
- Does `dis-apim-operator` stay in this repository until RFC 0015 removes it?
- Does the Altinn syncroot data stay in the Altinn organisation?
- Does the stack `adminservices-test/altinn-monitor-test-rg` stay public, or does it move to the private `adminservices` repository? The stack manages the test Grafana, the k6 cluster and Prometheus rule groups. It contains many subscription identifiers and Entra identifiers.
- Does the `grafana` module move, stay, or go away?
- Where does `rfcs/` go?

The implementation must resolve these questions:

- Which runner do the lint jobs and the test jobs of the new operators repository use?
- Do the operators change the `repository` tag on the Azure resources that already exist?
- Which inputs and which state layout do the merged Terraform actions use?
- Does the `observability` module have a counterpart in `dis-way/terraform-azurerm-dis-modules`? Issue #4434 does not confirm it.

The analysis did not check these items:

- The package lists of the two organisations. The token for the analysis did not have the permission to read packages.
- The Azure DevOps pipelines. A pipeline can use a module or an image from this repository.

# Future possibilities
[future-possibilities]: #future-possibilities

- The team can archive the deprecated action folders and remove them when no pin refers to them.
- When RFC 0015 removes `dis-apim-operator`, the `services/` folder in this repository becomes empty.
- The new operators repository can get its own release configuration and its own contributor guide.
- The product documentation can point to one organisation for all DIS code.

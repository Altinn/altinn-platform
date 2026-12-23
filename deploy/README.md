# deploy

Kubernetes manifests this repo ships to the clusters.

CI publishes `common/` to the container registry (`altinncr.azurecr.io/dis/...`)
as a Flux OCI artifact. Flux running on the clusters pulls the artifact and
applies it. So: edit a file here, run the publish workflow, and the change
reaches the clusters a few minutes later.

Only the manifests live here. The CI identity allowed to push them is set up
separately in `infrastructure/syncroots/`.

The admin syncroot and the tenant templates of dis-console moved to an internal
repository of the platform team. That repository also publishes them.

That repository also builds the dis-console image that `common/` uses. Renovate
does not update this image, so change the version by hand.

## Folders

| Folder | Published as | Applied on | What it is |
|---|---|---|---|
| `common/` | `dis/syncroot` | the DIS cluster in each environment | the `product-dis` namespace and DIS apps (e.g. dis-console) |

### common/

`base/` holds shared resources. Each environment folder is what Flux applies in
that environment. A cluster pulls the artifact tag for its environment and
applies the folder with the same name — e.g. the `at22` cluster pulls tag
`at22` and applies `common/at22`.

## Ship a change

1. Edit the files and merge the change to `main`.
2. Run the **Publish DIS Syncroot Artifact** workflow for the target environment
   (GitHub Actions).
3. Flux applies it on the clusters within ~5 minutes.

## Conventions

- Plain YAML, no inline comments. Put the "why" in this README or the pull request.
- The environment is the artifact tag: `at22 at23 at24 tt02 yt01 prod`.

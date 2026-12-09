# renovate: datasource=docker packageName=ghcr.io/altinn/altinn-platform/azure-devops-agent
FROM ghcr.io/altinn/altinn-platform/azure-devops-agent:v1.4.1@sha256:eb8d2ad23d6e7d383ecbbd09275ec1a0fb47075ae821b24ea85961020aec6bc4
COPY scripts/install.sh .
RUN ./install.sh

# Wrapper around the base image entrypoint, sets up git authentication with a
# GitHub App installation token before starting the agent
COPY scripts/gh-app-token.sh scripts/entrypoint.sh /azp/
COPY scripts/git-credential-gh-app.sh /usr/local/bin/git-credential-gh-app
RUN chmod +x /azp/gh-app-token.sh /azp/entrypoint.sh /usr/local/bin/git-credential-gh-app

ENTRYPOINT [ "/azp/entrypoint.sh" ]

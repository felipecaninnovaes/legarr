# Architecture Decision Records

Decisões difíceis de reverter, com contexto e alternativas. Crie com `/adr`. Modelo: [0000-template.md](0000-template.md).

| Nº | Decisão | Status |
|---|---|---|
| [0001](0001-record-architecture-decisions.md) | Registrar decisões arquiteturais com ADRs | aceito |
| [0002](0002-ai-development-foundation.md) | Fundação para desenvolvimento assistido por IA | aceito (squash substituído por 0007) |
| [0003](0003-go-react-single-binary-stack.md) | Stack: Go + React em binário único, SQLite, Docker | aceito |
| [0004](0004-config-file-yaml.md) | Configuração em `config.yaml` lida com `goccy/go-yaml` | aceito |
| [0005](0005-arr-instances-in-config-file.md) | Instâncias do Sonarr/Radarr só no `config.yaml`, com token de webhook por instância | aceito |
| [0006](0006-docker-image-distribution.md) | Imagem Docker no GHCR: tags, entrypoint com `PUID`/`PGID` e scan com Trivy | aceito |
| [0007](0007-linear-history-rebase-merge.md) | Histórico linear: merge por rebase, sem squash | aceito |
| [0008](0008-sqlite-driver-and-migrations.md) | SQLite com `modernc.org/sqlite` e migrações próprias | aceito |
| [0009](0009-credentials-and-sessions.md) | PBKDF2, sessões no banco, API key legível e recuperação por arquivo | aceito |

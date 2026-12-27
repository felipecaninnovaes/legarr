# 0006 — Distribuição da imagem Docker: GHCR, esquema de tags, entrypoint com `PUID`/`PGID` e scan com Trivy

- **Status:** aceito
- **Data:** 2026-12-27
- **Decisores:** Felipe Canin Novaes

## Contexto
O [ADR 0003](0003-go-react-single-binary-stack.md) decidiu distribuir o legarr como imagem Docker com `ffmpeg`, mas deixou o Dockerfile para a spec que precisasse dele. Essa spec é a [0003](../specs/0003-docker-image/spec.md). Quatro escolhas dela são difíceis de reverter depois que alguém fizer o primeiro pull, porque viram contrato público ou modelo de execução:

- **Onde a imagem mora e como se chama.** Quem instalou guarda o nome no `compose`. Trocar de registry ou de nome quebra o `docker compose pull`.
- **Quais tags existem e o que cada uma promete.** Quem fixa `latest` espera só versões estáveis. Quem fixa `X.Y` espera só correções.
- **Como o container escolhe o dono dos arquivos.** As imagens das *arr usam `PUID`/`PGID`, e as legendas precisam ser legíveis e removíveis pelo Sonarr, pelo Radarr e pelo player.
- **O que bloqueia uma publicação.** Um scan que falha por qualquer CVE trava todo release. Um scan que nunca falha não protege ninguém.

Restrições da spec: só actions oficiais e o scanner como dependências novas, PR de fork sem segredos, permissões mínimas por job, e o legarr nunca rodando como root por padrão.

## Opções consideradas
Registry:
1. **GHCR (`ghcr.io/felipecaninnovaes/legarr`).** Prós: autenticado pelo `GITHUB_TOKEN`, sem segredo extra; o pacote fica ligado ao repositório; aceita atestação e SBOM no registry. Contras: menos conhecido que o Docker Hub.
2. **Docker Hub.** Prós: é o padrão de `docker pull` sem prefixo. Contras: exige conta e token como segredo, e tem limite de pull anônimo.

Tags:
1. **`edge` + `sha-<7>` em `main`; `X.Y.Z`, `X.Y` e `latest` em tag `vX.Y.Z`; pré-release só com a tag exata.** Prós: `latest` só aponta para release estável, como nas *arr; `edge` dá o canal de teste. Contras: mais tags para explicar no README.
2. **`latest` em todo push de `main`.** Prós: simples. Contras: quem usa `latest` recebe código não lançado.

Dono dos arquivos e execução:
1. **Container sobe como root, entrypoint em shell ajusta `PUID`/`PGID`, faz `chown` só no `/config` e `exec su-exec` para o legarr.** Prós: mesmo modelo das *arr; o binário fica igual dentro e fora do container; `su-exec` é pacote oficial do Alpine, MIT, e faz `exec` sem fork, o que deixa o legarr como PID 1. Contras: a validação em shell só é testada pelo smoke test, não pelo `just check`.
2. **Subcomando Go que faz `setuid`/`setgid` e reexecuta o binário.** Prós: validação com teste unitário. Contras: código privilegiado no binário de produção, que só faz sentido no container, e mudança no modelo de execução do legarr.
3. **`USER` fixo no Dockerfile, sem `PUID`/`PGID`.** Prós: nunca há root. Contras: o dono das legendas fica preso a um UID que quase nunca é o do host, o que quebra a remoção pelas *arr.

Scanner:
1. **Trivy, falhando só em CVE `CRITICAL` com correção disponível (`ignore-unfixed`).** Prós: lê os pacotes `apk` e os módulos do binário Go; a opção corresponde exatamente ao critério da spec; Apache-2.0. Contras: a action já teve tags reescritas num ataque de cadeia de suprimentos.
2. **Grype (`only-fixed`).** Prós: cobertura equivalente, Apache-2.0. Contras: menos usado junto do `docker/build-push-action`; sem vantagem que justifique a troca.

## Decisão
Escolhemos o **GHCR**, o **esquema de tags 1**, o **entrypoint em shell com `su-exec`** e o **Trivy**. A opção 1 de cada grupo atende o modelo mental das *arr, que é o objetivo da spec, sem segredo extra no CI e sem código privilegiado no binário.

O que vira contrato público:
- **Imagem:** `ghcr.io/felipecaninnovaes/legarr`, para `linux/amd64` e `linux/arm64`.
- **Tags:** `edge` e `sha-<7>` a cada push em `main`. `X.Y.Z`, `X.Y` e `latest` a cada tag git `vX.Y.Z`. Uma tag fora do padrão (ex.: `v1.0.0-rc1`) publica só a tag exata e não move `latest` nem `X.Y`.
- **Variáveis do container:** `PUID` e `PGID` (padrão `1000`, inteiros não negativos, senão o container não sobe) e `TZ`. Elas são lidas só pelo entrypoint. A imagem define `LEGARR_CONFIG_DIR=/config`, e o `config.yaml` e as `LEGARR_*` do [ADR 0004](0004-config-file-yaml.md) não mudam.
- **Execução:** o container começa como root só para ajustar o usuário `legarr` e o dono de `/config`. O legarr roda sem root, como PID 1. O entrypoint nunca toca na mídia.
- **Bloqueio de publicação:** CVE `CRITICAL` com correção disponível na imagem faz o CI falhar, no PR e antes de publicar. Publicações levam atestação de proveniência e SBOM no GHCR.

## Consequências
- ✅ `docker compose up` com as mesmas variáveis e volumes das *arr. As legendas saem com o dono que a pessoa escolheu.
- ✅ Publicar não exige segredo além do `GITHUB_TOKEN`. PR de fork constrói e testa sem permissão de escrita.
- ✅ Cada imagem publicada pode ser verificada com `gh attestation verify`.
- ⚠️ Trocar de registry ou de nome exige publicar nos dois por um tempo e avisar no README. Mudar o significado de uma tag existente é breaking.
- ⚠️ O container ainda começa como root. Rodar com `user:` do Docker fica fora de escopo e, se vier, pede ajuste no entrypoint.
- ⚠️ Uma CVE crítica nova numa dependência do Alpine pode bloquear um release sem relação com o código. Normalmente basta reconstruir com o `apk` atualizado; um falso positivo vai para `.trivyignore` com justificativa.
- ⚠️ A `aquasecurity/trivy-action` precisa ficar fixada por SHA de commit, e quem atualizar a versão tem que conferir o SHA.

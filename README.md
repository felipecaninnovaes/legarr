# legarr

Legendas **pt-BR** para a sua biblioteca do **Sonarr** e do **Radarr**, mesmo quando ninguém publicou uma.

Muitos lançamentos, principalmente de anime, não têm legenda em português, e ferramentas como o [Bazarr](https://github.com/morpheus65535/bazarr) não encontram nada para baixar. O legarr verifica se o vídeo já tem legenda pt-BR. Se não tiver, ele **traduz uma legenda que o arquivo já tem** (por exemplo, a faixa em inglês embutida no MKV) com um provedor de tradução plugável, que pode ser um LLM local via Ollama ou qualquer API compatível com OpenAI. A interface web segue o visual das *arr.

> **Status:** em desenvolvimento inicial. Já existem o núcleo de tradução por arquivo, disparado pela API HTTP ou pelo webhook do Sonarr/Radarr, e a imagem Docker. A UI ainda não existe.

## Instalação com Docker

A imagem `ghcr.io/felipecaninnovaes/legarr` (`linux/amd64` e `linux/arm64`) já traz o `ffmpeg` e segue o modelo das imagens das *arr: configuração em `/config`, `PUID`/`PGID` e `TZ`.

```bash
curl -O https://raw.githubusercontent.com/felipecaninnovaes/legarr/main/docker-compose.example.yml
mv docker-compose.example.yml docker-compose.yml   # troque /caminho/da/midia
docker compose up -d                               # http://localhost:6868
```

Na primeira subida, o legarr cria `./config/config.yaml` e sobe "não configurado" até você informar o provedor de tradução (veja [Configuração](#configuração)). Depois de editar o arquivo, rode `docker compose restart legarr`.

- **`PUID`/`PGID`** (padrão `1000`): o usuário que roda o legarr e é dono das legendas e do `/config`. Use os mesmos do Sonarr/Radarr, para que eles e o player leiam e removam as legendas sem erro de permissão. O container sobe como root só para ajustar esse usuário e o dono do `/config`; a mídia nunca tem o dono alterado. `PUID=0` funciona, mas roda o legarr como root: evite. Valor que não seja um inteiro não negativo impede a subida.
- **Mídia no mesmo caminho das *arr.** Monte a biblioteca no mesmo caminho que o Sonarr/Radarr usam (no exemplo, `/data`) e aponte `LEGARR_MEDIA_ROOTS` para ele. Assim o caminho que chega pelo webhook já vale no legarr, sem `path_mappings`. Se os caminhos forem diferentes, use `path_mappings` na instância.
- **`TZ`:** o fuso dos logs, ex.: `America/Sao_Paulo`.
- **Tags:** `latest` e `X.Y.Z`/`X.Y` são releases; `edge` acompanha a `main` e `sha-<commit>` fixa um build.
- **Saúde:** a imagem tem `HEALTHCHECK` (`legarr healthcheck`, que consulta `GET /api/health`), visível em `docker ps`.
- **Proveniência:** `gh attestation verify oci://ghcr.io/felipecaninnovaes/legarr:latest --owner felipecaninnovaes`.

Para construir e testar a imagem localmente: `just docker-smoke`.

## Rodando localmente

Requer [devbox](https://www.jetify.com/devbox) (Go, Node, pnpm e as demais ferramentas são fixadas em `devbox.json`).

```bash
devbox shell        # ou: direnv allow
just setup          # dependências e git hooks
just build          # gera bin/legarr com a UI embutida
./bin/legarr        # http://localhost:6868
```

Desenvolvimento com hot reload:

```bash
go run ./cmd/legarr     # API na porta 6868
pnpm -C web dev         # UI no Vite, com proxy de /api para a 6868
```

Requer `ffmpeg`/`ffprobe` no `PATH` (o `devbox shell` já inclui).

## Configuração

Na primeira subida, o legarr cria `$LEGARR_CONFIG_DIR/config.yaml` (padrão `/config`) com os valores padrão comentados e permissão `0600`. Enquanto faltarem `translator.base_url`, `translator.model` ou `media_roots`, ele sobe em modo "não configurado", e `POST /api/translations` responde `503` com a lista do que falta. Edite o arquivo e reinicie. Toda chave, exceto `instances`, tem uma variável de ambiente equivalente, que tem precedência sobre o arquivo: veja [.env.example](.env.example) e o [ADR 0004](docs/adr/0004-config-file-yaml.md). As instâncias do Sonarr e do Radarr só existem no arquivo ([ADR 0005](docs/adr/0005-arr-instances-in-config-file.md)).

## Traduzindo um vídeo

```bash
curl -s -X POST localhost:6868/api/translations \
  -H 'Content-Type: application/json' \
  -d '{"path": "/tv/Show/Season 01/Show S01E01.mkv"}'
# → 202 {"id": "3f9c…", "status": "queued", ...}

curl -s localhost:6868/api/translations/3f9c…
# → {"status": "done", "output": "/tv/Show/Season 01/Show S01E01.pt-BR.srt", "source": {"language": "eng", "kind": "embedded", "track": 2}, ...}
```

O caminho precisa estar dentro de `media_roots`. Os jobs terminam como `done`, `skipped` (por exemplo, `already_has_portuguese`, `no_source` ou `output_exists`) ou `failed`, e o campo `reason` traz o motivo. O legarr nunca altera o vídeo nem legendas existentes: ele só cria `<vídeo>.pt-BR.srt|ass`. A fila fica em memória e se perde ao reiniciar.

### Teste manual com Ollama

Os testes automáticos nunca chamam um LLM real. Para testar de ponta a ponta:

```bash
ollama pull qwen3:8b            # ou outro modelo
export LEGARR_CONFIG_DIR=$PWD/.legarr LEGARR_MEDIA_ROOTS=$HOME/Videos
export LEGARR_TRANSLATOR_BASE_URL=http://localhost:11434/v1 LEGARR_TRANSLATOR_MODEL=qwen3:8b
go run ./cmd/legarr
# em outro terminal: o POST acima com um vídeo em ~/Videos que tenha legenda em inglês
```

## Webhook do Sonarr e do Radarr

Com o webhook configurado, cada arquivo que o Sonarr ou o Radarr importar ou atualizar entra na fila de tradução sozinho. Quando a legenda é gravada, o legarr pede um rescan à *arr, que passa a mostrar a `.pt-BR`.

1. No `config.yaml`, declare a instância. Gere o token com `openssl rand -hex 32`:
   ```yaml
   instances:
     - name: sonarr
       type: sonarr                 # ou radarr
       url: http://sonarr:8989
       api_key: "<Settings → General → API Key>"
       webhook_token: "<token gerado>"
       path_mappings:               # só se a *arr vê os arquivos em outro caminho
         - from: /data/tv           # caminho na *arr
           to: /tv                  # o mesmo diretório no legarr (dentro de media_roots)
   ```
2. Na *arr, crie **Settings → Connect → + → Webhook**:
   - **URL:** `http://legarr:6868/api/webhooks/sonarr` (o `name` da instância);
   - **Method:** `POST`; **Username:** qualquer valor; **Password:** o `webhook_token`;
   - **Triggers:** *On File Import* (no Radarr, *On Import*) e *On File Upgrade* (no Radarr, *On Upgrade*). Os demais eventos são aceitos e ignorados, inclusive *On Import Complete*.
3. Reinicie o legarr e clique em **Test** na *arr. A resposta deve ser `200`.

Sem `webhook_token`, toda chamada responde `401`. O token precisa ter pelo menos 32 caracteres. O token vai em Basic auth: use HTTPS (um proxy reverso) se a *arr e o legarr não estiverem na mesma rede confiável. O resultado do rescan aparece em `GET /api/translations/{id}`, em `rescan.status` (`pending`, `ok` ou `failed` com `reason`, por exemplo `request_failed: timeout` ou `http_status: 401 Unauthorized`; o erro completo fica no log). O legarr não segue redirects da *arr: aponte a `url` direto para ela, e não para uma página de login. O rescan roda depois da tradução, no mesmo worker, e espera até 30 s. Uma *arr fora do ar atrasa a fila, mas não marca o job como falho.

### Teste manual com uma *arr real

Os testes automáticos usam uma *arr falsa. Para conferir com uma real:

1. Suba o legarr configurado (veja o teste com Ollama acima) com a instância no `config.yaml`. A `url` precisa ser alcançável a partir do legarr.
2. Na *arr, crie o webhook como acima e clique em **Test**. Deve aparecer `200`, e nenhum job é criado.
3. Importe um episódio ou filme com legenda em inglês (ou use **Manual Import**). O log do legarr mostra `translation queued` e depois `rescan requested`.
4. Na *arr, abra o episódio ou filme: a legenda `pt-BR` aparece em *Files*/*Extras*.
5. Para conferir o upgrade, rode **Search** com um perfil que aceite uma qualidade melhor. A `.pt-BR` antiga vai para a lixeira da *arr, e o arquivo novo é traduzido.

## Contribuindo

| Comando | Faz |
|---|---|
| `just check` | fmt-check + lint + testes (o mesmo que o CI roda) |
| `just test <alvo>` | um pacote Go (`internal/httpapi`), um teste (`./internal/httpapi -run TestHealth`) ou um arquivo web (`web/src/App.test.tsx`) |
| `just fmt` | formata Go (gofmt) e web (biome) |

- Branches curtas a partir de `main` (`feat/`, `fix/`, …), PR com rebase merge (histórico linear, sem squash) e [Conventional Commits](https://www.conventionalcommits.org/pt-br/).
- Toda mudança de comportamento vem com teste.
- Arquitetura: [docs/architecture.md](docs/architecture.md) · Decisões: [docs/adr/](docs/adr/) · Segurança: [SECURITY.md](SECURITY.md).

## Desenvolvimento com IA

Este repositório foi criado a partir de um modelo para desenvolvimento com **Claude Code**: contexto em [CLAUDE.md](CLAUDE.md), fluxo spec-driven (`/spec` → `/plan` → `/implement` → `/review` → `/ship`), hooks que bloqueiam segredos e commits na `main` e um contrato único de comandos via `just`. Detalhes em [docs/workflow.md](docs/workflow.md); os princípios estão em [docs/ai-guidelines.md](docs/ai-guidelines.md).

## Licença
[MIT](LICENSE) © Felipe Canin Novaes

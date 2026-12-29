# Arquitetura

> Só o que **não** é óbvio lendo o código: fronteiras, fluxos, integrações e o porquê. Estrutura de pastas o agente descobre sozinho — não liste aqui.

## Contexto
O legarr roda self-hosted, normalmente num container ao lado do Sonarr e do Radarr, com acesso às mesmas bibliotecas de mídia. Quem usa é a pessoa que administra o servidor de mídia, pela UI web, que segue o visual das *arr. O legarr **não procura** legendas em provedores (isso é do Bazarr): ele **gera** a legenda pt-BR traduzindo outra legenda que o arquivo já tem.

```
Sonarr / Radarr ──webhook / API──▶ legarr ──▶ ffprobe/ffmpeg (ler e extrair faixas)
                                     │   └──▶ provedor de tradução (LLM, API compatível com OpenAI)
                                     └──▶ grava <video>.pt-BR.srt|ass ao lado do vídeo · config.yaml (/config) · legarr.db (/config)
```

## Componentes
Estilo hexagonal: o núcleo não importa adapters; adapters implementam portas declaradas pelo núcleo.

| Componente | Responsabilidade | Depende de |
|---|---|---|
| `internal/translation` (núcleo) | Decidir se falta pt-BR, escolher a legenda de origem, traduzir em lotes validados, gravar sem sobrescrever; fila com 1 worker, gravada na porta `Store` a cada mudança de estado; retomar, cancelar e repetir jobs; pedir rescan depois de jobs de webhook | só portas (`Prober`, `Translator`, `Rescanner`, `Store`) e `internal/subtitle` |
| `internal/subtitle` | Parse e render de SRT e ASS/SSA; separa o texto das tags (marcadores `<N>`) e preserva tempos, cabeçalhos e estilos | stdlib |
| `internal/auth` | Conta única, hash de senha, sessões, API key, limite de tentativas por IP (por `/64` em IPv6) e pedido de `reset-auth` ([ADR 0009](adr/0009-credentials-and-sessions.md)) | só a porta `Store` |
| `internal/httpapi` | API JSON em `/api/` e SPA (fallback para `index.html`); cookie de sessão, IP do cliente e acesso por rota; webhook das *arr com autenticação por instância | núcleo (interface `Translations`), `internal/auth` (interface `Auth`), `internal/arr` (payload e mapeamentos) |
| `internal/arr` | Lê o webhook do Sonarr/Radarr, aplica os `path_mappings` e implementa a porta `Rescanner` (`POST /api/v3/command`) | stdlib, HTTP das *arr |
| `internal/config` | `config.yaml` + variáveis `LEGARR_*` ([ADR 0004](adr/0004-config-file-yaml.md)); `instances` só no arquivo ([ADR 0005](adr/0005-arr-instances-in-config-file.md)) | `goccy/go-yaml` |
| `internal/ffmpeg` | Adapter da porta `Prober`: lista faixas (`ffprobe`) e extrai SRT/ASS (`ffmpeg`) | binários no `PATH` |
| `internal/openai` | Adapter da porta `Translator`: API *chat completions* compatível com OpenAI | provedor HTTP |
| `cmd/legarr` | Carrega a configuração, liga adapters e núcleo, inicia o worker; `legarr healthcheck` consulta `GET /api/health` em `LEGARR_ADDR` (usado pelo `HEALTHCHECK` da imagem); `legarr reset-auth` pede a recuperação do acesso | todos |
| `web/` | UI React em pt-BR, com as seções Atividade (Fila e Histórico) e Configurações (Segurança), atrás do `AuthGate`, que mostra o primeiro acesso ou o login e desmonta as telas quando a API responde `401`; o build vai para `web/dist`, embutido via `go:embed`. Consulta a API a cada 5 s só com a aba visível (`usePolling`); rotas próprias pela History API (`router.ts`); traduz os códigos de `reason` (`activity/reasons.ts`), então um código novo no núcleo pede um texto ali | API |
| porta `MediaLibrary` *(prevista)* | Listar séries e filmes (varredura da biblioteca) | adapters Sonarr e Radarr |
| `internal/sqlite` | Implementa as portas `Store` do núcleo e de `internal/auth` em `$LEGARR_CONFIG_DIR/legarr.db`: abertura com trava exclusiva, migrações e consultas. Só ele conhece o driver e o SQL ([ADR 0008](adr/0008-sqlite-driver-and-migrations.md)) | `modernc.org/sqlite` |

## Fluxos principais
**Tradução de um vídeo (`POST /api/translations`):** `httpapi` → `Service.Submit` valida o caminho (resolve symlinks, exige estar em `media_roots`, ser um arquivo regular e ter extensão de vídeo) e deduplica jobs em andamento → grava o job no banco → fila FIFO → valida o caminho de novo → `Runner.Run`:
1. lista as legendas externas `<base>.<tags>.<srt|ass|ssa>` e as faixas embutidas (`Prober.Tracks`);
2. se já houver português (pt, por, pob, pt-BR; não conta pt-PT, forced, imagem nem arquivo vazio) → `skipped`;
3. escolhe a origem pela ordem de `source_languages` (completa > forced/signs, comum > SDH, externa > embutida);
4. lê ou extrai (`Prober.Extract`) e faz o parse com `internal/subtitle`;
5. traduz em lotes (`batch_size`), com as 5 traduções anteriores como contexto; cada resposta precisa ter exatamente um texto por ID, senão há nova tentativa (até 3);
6. grava `<base>.pt-BR.<srt|ass>` em temporário oculto (`.legarr-*.tmp`) + hard link, que nunca sobrescreve um arquivo existente.

O progresso (`translated_cues`/`total_cues`) e o resultado ficam em `GET /api/translations/{id}`.

**Persistência e retomada:** os jobs ativos ficam em memória e são espelhados no banco a cada mudança de estado; os terminados ficam só no banco. O progresso não é gravado a cada lote. Um `202` só sai depois da gravação.
- **Encerramento limpo:** o job em andamento volta a `queued`, à frente da fila. O worker sempre para antes de o banco fechar.
- **Queda:** um job encontrado como `running` recomeça do início; na 3ª interrupção, termina `failed` (`interrupted`).
- **Rescan `pending`:** é pedido de novo na subida, antes do primeiro job.
- **Falha ao gravar um resultado:** vai para o log, o job continua visível em memória e a gravação é tentada de novo antes do próximo job e no encerramento.
- **Subida:** a porta TCP é aberta antes de ler a fila, para uma porta ocupada não contar como interrupção. Banco danificado, de versão mais nova ou em uso por outro processo impede a subida, sem alterar o arquivo.

**Listagem e ações** (com sessão ou `X-Api-Key`)**:** `GET /api/translations?state=active|finished`, `POST /api/translations/{id}/cancel`, `POST /api/translations/{id}/retry` e `DELETE /api/translations[/{id}]`. Cancelar o job em andamento encerra o contexto da execução; se a legenda já estiver no lugar, vale `done`. As rotas de `/api/` que alteram dados recusam navegadores de outra origem com `403` (`http.CrossOriginProtection`). Todas as rotas de `/api/`, exceto health e webhook, também recusam um `Host` público que não esteja em `LEGARR_ALLOWED_HOSTS`, contra DNS rebinding. Toda resposta proíbe a exibição em iframe (`denyFraming`). O webhook fica de fora das duas checagens, pois tem token.

**Conta e sessão (`/api/auth/*`):** a tabela `apiRoutes` (`internal/httpapi/server.go`) diz de que credencial cada rota precisa; o valor zero é o mais restrito, uma sessão. As checagens rodam na ordem `Host` → origem → credencial.
- **Primeiro acesso:** sem conta, `POST /api/auth/setup` cria uma, só a partir da rede local. O IP da conexão e todos os dos cabeçalhos de encaminhamento precisam ser locais: esses cabeçalhos só podem negar o acesso, nunca liberar. Um proxy confiável que não envia `X-Forwarded-For` também é recusado.
- **Login:** a tentativa ocupa uma vaga do limite antes do hash e a devolve se a senha estiver certa.
- **IP do cliente** (`internal/httpapi/clientip.go`): é o da conexão, a menos que ela venha de um proxy em `LEGARR_TRUSTED_PROXIES`. Nesse caso, é o primeiro endereço do `X-Forwarded-For`, da direita para a esquerda, que não é de um proxy confiável. O limite e a linha `login failed` usam esse IP; só o limitador (`internal/auth`) o agrupa por `/64`.
- **Sessão:** lida no banco a cada requisição, sem cache. O último uso é gravado, e o cookie reenviado, no máximo uma vez por hora.
- **Corridas:** toda troca de usuário ou senha grava um hash novo, e criar uma sessão exige que o hash conferido ainda seja o atual. Um login com a senha antiga não sobrevive à troca.
- **Recuperação:** `legarr reset-auth` só cria `reset-auth.request`, porque o servidor tem a trava exclusiva do banco. A subida apaga a conta e as sessões, remove o arquivo e se recusa a continuar se não conseguir removê-lo.

**Vídeo importado/atualizado (webhook do Sonarr/Radarr):** `POST /api/webhooks/{name}` → `httpapi` confere o Basic auth (senha = `webhook_token`, comparação em tempo constante; qualquer falha é o mesmo `401`) → `503` se não configurado → `arr.ParseWebhook` (só `eventType: Download` com `episodeFile`/`movieFile` vira job; `Test` e os demais eventos respondem `200`, inclusive o *import complete* do Sonarr v4, que também usa `Download`) → `arr.MapPath` (prefixo mais longo em fronteira de diretório) → `Service.SubmitTriggered`, com a mesma validação e deduplicação do fluxo manual. Um job manual em andamento para o mesmo vídeo adota a origem do webhook. Quando o job termina `done`, o próprio worker chama a porta `Rescanner` (`RescanSeries`/`RescanMovie`, timeout de 30 s, sem nova tentativa). Falha no rescan fica em `rescan.reason` e no log, e o job continua `done`. O rescan registra a `.pt-BR` como *extra file* na *arr, e é por isso que, num upgrade, a *arr manda a legenda antiga para a lixeira e o arquivo novo é traduzido.

## Integrações externas
| Sistema | Para quê | Como autenticamos | Variáveis de ambiente |
|---|---|---|---|
| Sonarr | Webhook de importação (entrada) e rescan da série (saída) | entrada: Basic auth com o `webhook_token`; saída: `X-Api-Key` | — (`instances` no `config.yaml`) |
| Radarr | Webhook de importação (entrada) e rescan do filme (saída) | entrada: Basic auth com o `webhook_token`; saída: `X-Api-Key` | — (`instances` no `config.yaml`) |
| Provedor de tradução | Traduzir as legendas | Bearer token (opcional para Ollama); a chave nunca aparece em logs, erros ou respostas | `LEGARR_TRANSLATOR_*` ou `translator.*` no `config.yaml` |
| ffprobe/ffmpeg | Inspecionar e extrair faixas | processo local | — |

Servidor HTTP: `LEGARR_ADDR` (padrão `:6868`), `LEGARR_ALLOWED_HOSTS` (nomes públicos aceitos; vazio por padrão) e `LEGARR_TRUSTED_PROXIES` (proxies cujo `X-Forwarded-For` vale; vazio por padrão, e um valor inválido impede a subida). Configuração: `LEGARR_CONFIG_DIR` (padrão `/config`).

## Distribuição
A imagem `ghcr.io/felipecaninnovaes/legarr` ([ADR 0006](adr/0006-docker-image-distribution.md)) é construída pelo `Dockerfile` em três estágios: o frontend e o binário Go, compilado por cross-compile, nascem na plataforma do build, e a imagem final é Alpine com `ffmpeg`, `tzdata` e `su-exec`. O container sobe como root só para o `docker/entrypoint.sh`, que valida `PUID`/`PGID`, entrega `$LEGARR_CONFIG_DIR` a esse usuário e faz `exec su-exec` para o legarr, que vira o PID 1 sem root. A mídia nunca tem o dono alterado.

O workflow `image` constrói `linux/amd64` e `linux/arm64` em todo PR, roda `docker/smoke-test.sh` (via `just docker-smoke-test`) e o Trivy. Ele publica no GHCR só a partir de `main` (`edge`, `sha-*`) e de tags `vX.Y.Z` (`X.Y.Z`, `X.Y`, `latest`), com SBOM, proveniência e atestação do GitHub. O `just check` não depende de Docker.

## Decisões
Ver [adr/](adr/), em especial [0003](adr/0003-go-react-single-binary-stack.md).

# 0001 — Plano técnico

- **Spec:** [spec.md](spec.md)
- **Status:** aprovado

## Abordagem
O núcleo fica no pacote `internal/translation` e depende só de duas portas que ele mesmo declara (`Prober` e `Translator`), seguindo a regra hexagonal de `.claude/rules/go.md`. O parsing de legendas fica em `internal/subtitle`, que é puro (bytes entram, bytes saem) e não conhece jobs nem provedores. Os adapters ficam em pacotes próprios: `internal/ffmpeg` (implementa `Prober`), `internal/openai` (implementa `Translator`) e `internal/config` (YAML + env). `internal/httpapi` recebe o serviço de traduções por interface, e `cmd/legarr/main.go` faz a ligação.

**Fluxo de um job** (`translation.Runner.Run`):
1. Lista as candidatas: arquivos externos `<base>.<tags>.<srt|ass|ssa>` no diretório do vídeo + faixas de `Prober.Tracks`. Cada candidata vira um `Candidate{Lang, Kind(external|embedded), Format(srt|ass|image|other), Forced, SignsSongs, SDH, ...}`. As tags de nome de arquivo (`forced`, `sdh`, `cc`, `hi`) e o título/disposition da faixa (`forced`, `hearing_impaired`, título contendo "signs"/"songs"/"sdh"/"cc") alimentam essas flags.
2. `HasPortuguese(cands)` (R1): `pt`, `por`, `pob`, `pt-BR` (sem caixa), exceto `pt-PT`, *forced* e imagem. Arquivo externo só conta se tiver tamanho > 0 (CA18). Se houver → `skipped/already_has_portuguese` (R2).
3. `SelectSource(cands, langs)` (R3): para cada idioma da lista, em ordem, filtra as elegíveis (SRT/ASS) e ordena por (externa antes de embutida, completa antes de forced/signs, não-SDH antes de SDH). Nenhuma → `skipped/no_source` (R4). Faixas `und`/sem tag não são elegíveis.
4. Lê a origem: externa via `os.ReadFile`; embutida via `Prober.Extract` (R5).
5. `subtitle.Decode` (UTF-8 com/sem BOM, UTF-16 com BOM, senão Windows-1252 — tabela própria de 32 entradas, sem dependência) → `subtitle.Parse` (SRT ou ASS) → `Document` com `Cues`. Zero falas traduzíveis → `skipped/empty_source`; erro → `failed/parse_error: linha N`.
6. Verifica cedo se o destino já existe (`skipped/output_exists`) para não gastar chamadas ao LLM; a checagem definitiva é na gravação.
7. Tradução em lotes (R6, R7): falas numeradas de 1 a N; lotes de `batch_size`; cada lote leva as **5 últimas falas já traduzidas como contexto** (questão em aberto resolvida: 5). Resposta validada (todo ID do lote, nenhum extra/repetido, texto não vazio); inválida ou erro → nova tentativa, até 3 no total; esgotou → `failed/translation_failed: <detalhe>`. Progresso (`translated_cues`/`total_cues`) reportado por callback após cada lote (R17).
8. `subtitle.Render` reaplica o texto traduzido e serializa; `writeAtomic` grava (R8).

**Preservação de tags (R6, CA12).** Cada fala é quebrada em segmentos de texto e de tag (`{\...}` no ASS; `<i>`, `<b>`, `<u>`, `<font ...>` e fechamentos no SRT). Tags no **início** e no **fim** ficam guardadas e nunca vão ao provedor. Tags **no meio** do texto viram marcadores numerados (`<1>`, `<2>`), e o prompt manda mantê-los. Na volta, marcadores desconhecidos são descartados e os que faltarem são reanexados no fim, em ordem, para que nenhum estilo se perca e nenhuma fala falhe por causa de tag. `\N` vai como quebra de linha e volta como `\N`. Linhas `Comment:` e falas de desenho (`{\p1}`) não são traduzidas. Cabeçalhos e seções do ASS são preservados byte a byte; só o campo `Text` dos `Dialogue:` muda (o campo é localizado pela linha `Format:` de `[Events]`).

**Protocolo com o provedor.** A porta é `Translate(ctx, Batch) ([]Line, error)` (lista, não map, para detectar IDs repetidos), com `Batch{SourceLang, TargetLang, Context []string, Lines []Line{ID, Text}}`. O adapter OpenAI manda um prompt de sistema fixo (tradução para pt-BR, manter marcadores `<N>`, nomes próprios e honoríficos, responder só com JSON `{"<id>": "<texto>"}`) e as falas como JSON. Ele tolera cercas de código ```` ```json ```` na resposta. A validação dos IDs fica no núcleo, para valer para qualquer adapter.

**Gravação sem sobrescrever (R8).** Escreve em `.legarr-<random>.tmp` no mesmo diretório, faz `fsync` e usa `os.Link(tmp, destino)`, que falha atomicamente se o destino já existir (`output_exists`), depois remove o temporário. Se o sistema de arquivos não suportar hard link (`EPERM`/`ENOTSUP`, por exemplo SMB/FUSE), cai para `Stat` + `Rename`, com janela de corrida documentada. O temporário é removido em qualquer falha (`defer`). Saída sempre UTF-8 sem BOM, com o mesmo formato da origem: SRT → `.pt-BR.srt`; ASS/SSA → `.pt-BR.ass` (SSA mantém o conteúdo original, e libass/players detectam pelo cabeçalho).

**Fila e jobs (R10–R13, R17).** `translation.Service` guarda um `map[id]*Job` sob mutex, um canal FIFO e **1 worker** (goroutine iniciada com o `ctx` do `main`). O ID é aleatório (`crypto/rand`, 16 hex). Um índice `caminhoResolvido → id` deduplica jobs `queued`/`running` (CA23). `Get` devolve uma cópia (snapshot). `Submit` valida o caminho com `ResolveVideoPath(roots, p)`: UTF-8 válido, absoluto, sem elemento `..`, `filepath.EvalSymlinks`, dentro de uma raiz (também resolvida) via `filepath.Rel`, arquivo regular, extensão de vídeo conhecida (R12). Tudo daí em diante usa o caminho **resolvido** (a saída vai ao lado do arquivo real).

**Configuração (R14–R16).** `config.Load(dir)` lê `config.yaml` com `github.com/goccy/go-yaml` (erros com linha e coluna, MIT, mantida → ADR 0004), em modo estrito (chave desconhecida é erro com linha), e depois aplica as variáveis de ambiente. Se o arquivo não existir, grava um modelo comentado com `0600` (`os.OpenFile(..., O_CREATE|O_EXCL, 0o600)`). `Missing()` lista o que falta (`translator.base_url`, `translator.model`, `media_roots`). A `api_key` usa o tipo `config.Secret`, cujos `String`, `LogValue` e `MarshalJSON` devolvem `***`. O adapter OpenAI também remove a chave de qualquer texto de erro (provedores ecoam a chave em respostas 401), cobrindo o CA28. Chave nova além do R14: `translator.timeout` / `LEGARR_TRANSLATOR_TIMEOUT` (duração, padrão `120s`), porque a spec pede timeout configurável nos casos de borda.

**HTTP.** `httpapi.NewHandler(Options{Static, Translations, Missing})`. `POST /api/translations` usa `http.MaxBytesReader` de 4 KiB e responde `202` para um job novo, `200` para um existente, `400` para entrada inválida e `503` com `{"error", "missing": [...]}` quando não configurado. `GET /api/translations/{id}` responde `200` ou `404`. Erros saem como `{"error": "..."}`. As rotas `/api/health` e a SPA continuam iguais (invariante): os testes atuais seguem passando sem alteração de comportamento.

Padrões seguidos: roteamento com `http.ServeMux` e padrões com método (`internal/httpapi/server.go:17-21`); JSON via `encoding/json` direto no handler (`server.go:24-27`); testes de tabela com `t.Run` e `httptest` (`internal/httpapi/server_test.go:44-63`); `slog` e shutdown por `signal.NotifyContext` (`cmd/legarr/main.go:37-60`).

Pontos a **não** copiar: `main.go` lê `LEGARR_ADDR` direto com `os.Getenv`. Ele continua assim (não é chave do `config.yaml` nesta spec), mas as novas variáveis passam por `internal/config`, não por `Getenv` espalhado.

## Alternativas descartadas
| Alternativa | Por que não |
|---|---|
| `gopkg.in/yaml.v3` | Arquivado. |
| `sigs.k8s.io/yaml` | Converte YAML → JSON e decodifica como JSON: o erro de tipo perde a linha (CA27). |
| `go.yaml.in/yaml/v3` (fork mantido pela org YAML) | Viável. `goccy/go-yaml` tem mensagens de erro com linha/coluna e trecho, mais úteis para o usuário. Fica registrado no ADR como segunda opção. |
| `golang.org/x/text` para Windows-1252 | Dependência inteira por uma tabela de 32 runas; a stdlib já cobre UTF-8/UTF-16. |
| Biblioteca de parsing SRT/ASS (ex.: `asticode/go-astisub`) | Normaliza o ASS e perde cabeçalhos, campos e formatação originais; precisamos de preservação byte a byte fora do texto. |
| Mandar a fala inteira (com tags) ao LLM | Viola o R6, e LLMs corrompem `{\...}` com frequência. |
| Remover tags internas sem marcador | Perde estilos no meio da fala (CA12 exige manter `{\i0}`). |
| `os.Rename` direto | Sobrescreve o destino silenciosamente (viola o R8 numa corrida). |
| Guardar a validação de IDs no adapter | Cada novo adapter teria que repetir; o R7 é regra do domínio. |
| Validação de caminho em `httpapi` | A deduplicação (CA23) precisa do caminho resolvido dentro do serviço; manter num lugar só evita divergência. |

## Mudanças
| Módulo / arquivo | Mudança | Requisitos |
|---|---|---|
| `devbox.json`, `devbox.lock` | adiciona `ffmpeg` (CI e CA30) | R5 |
| `docs/adr/0004-*.md` | biblioteca YAML e formato do `config.yaml` | R14, R15 |
| `internal/subtitle/` (novo) | `Decode`, parse/serialize SRT e ASS, segmentação de tags, `Render` | R6, R8 |
| `internal/translation/lang.go` (novo) | normalização de códigos de idioma (639-1/639-2 T/B, regiões) | R1, R3 |
| `internal/translation/candidates.go` (novo) | descoberta de externas, `Candidate`, `HasPortuguese`, `SelectSource` | R1–R4 |
| `internal/translation/translate.go` (novo) | porta `Translator`, lotes, contexto, validação, retries, progresso | R6, R7, R17 |
| `internal/translation/output.go` (novo) | nome de saída e `writeAtomic` sem sobrescrever | R8 |
| `internal/translation/runner.go` (novo) | porta `Prober`; orquestração de um job → `Result` | R2, R4, R5, R8 |
| `internal/translation/service.go`, `path.go` (novos) | jobs em memória, fila com 1 worker, dedup, `ResolveVideoPath` | R11–R13, R17 |
| `internal/config/` (novo) | `Load`, modelo padrão comentado, env, `Missing`, `Secret` | R14–R16 |
| `internal/openai/` (novo) | adapter chat completions | R9, R16 |
| `internal/ffmpeg/` (novo) | adapter `ffprobe`/`ffmpeg` | R5 |
| `internal/httpapi/server.go` | `Options`; rotas `POST`/`GET /api/translations` | R10–R12, R15 |
| `cmd/legarr/main.go` | carrega config, monta adapters/serviço, inicia o worker | R14, R15 |
| `.env.example`, `README.md`, `docs/architecture.md`, `CHANGELOG.md` | variáveis novas, teste manual com Ollama, componentes reais | — |

## Contratos alterados
- **API HTTP nova** (aditiva, nada existente muda):
  - `POST /api/translations` `{"path": "/abs/video.mkv"}` → `202` (novo) ou `200` (existente) com o job; `400 {"error"}`; `415` se o `Content-Type` não for `application/json` (proteção contra CSRF: o navegador exige preflight de CORS); `503 {"error", "missing": [...]}`.
  - `GET /api/translations/{id}` → `200` ou `404 {"error"}`. Formato do job:
    ```json
    {"id": "a1b2…", "status": "running", "path": "/media/tv/Show S01E01.mkv",
     "reason": "", "output": "", "source": {"language": "en", "kind": "embedded", "track": 2},
     "translated_cues": 50, "total_cues": 120,
     "created_at": "2026-12-27T12:00:00Z", "finished_at": null}
    ```
    `reason` usa um código estável no começo (`already_has_portuguese`, `no_source`, `empty_source`, `output_exists`, `parse_error`, `probe_error`, `extract_error`, `translation_failed`, `write_error`), opcionalmente seguido de `: detalhe`. Campos vazios são omitidos (`omitempty`); `source` aparece quando já houver uma escolhida; `file` substitui `track` nas externas.
- **Arquivo de configuração novo** `$LEGARR_CONFIG_DIR/config.yaml` (formato no ADR 0004) e as variáveis `LEGARR_CONFIG_DIR`, `LEGARR_MEDIA_ROOTS`, `LEGARR_SOURCE_LANGUAGES`, `LEGARR_TRANSLATOR_{BASE_URL,API_KEY,MODEL,BATCH_SIZE,TIMEOUT}`.
- **Arquivos gravados no disco do usuário:** `<base>.pt-BR.srt|ass` (convenção já reconhecida pelas *arr/Plex/Jellyfin).
- `httpapi.NewHandler` muda de assinatura (interno, só `main` e os testes usam).

## Estratégia de teste
Nenhum teste chama rede ou LLM; o tradutor e o prober falsos ficam em `internal/translation/fakes_test.go`. Os testes de arquivo usam `t.TempDir()`.

| Requisito / CA | Tipo de teste | Onde |
|---|---|---|
| R1 / CA2, CA3, CA4 | unitário (tabela de candidatas) | `internal/translation/candidates_test.go` |
| R1, R2 / CA1, CA4 | job (runner + fakes) | `internal/translation/runner_test.go` |
| R3 / CA5–CA8 | unitário (`SelectSource`) + job | `candidates_test.go`, `runner_test.go` |
| R4 / CA9, CA10 | job | `runner_test.go` |
| R5 | unitário (parse de JSON do ffprobe a partir de fixture; argumentos do ffmpeg) | `internal/ffmpeg/ffmpeg_test.go` |
| R5, R8 / CA30 | integração com `ffmpeg` real (gera MKV; `t.Skip` sem ffmpeg) | `internal/ffmpeg/integration_test.go` |
| R6 / CA11 | unitário (lotes 50/50/20, IDs, contexto) | `internal/translation/translate_test.go` |
| R6 / CA12 | unitário (segmentação/render ASS) + job (arquivo gerado) | `internal/subtitle/ass_test.go`, `runner_test.go` |
| R6, R8 / CA13 | propriedade: round-trip mantém contagem e tempos (SRT e ASS) | `internal/subtitle/*_test.go`, `runner_test.go` |
| R7 / CA14, CA15, CA16 | unitário + job (nenhum `.pt-BR.*` nem `.tmp` no diretório) | `translate_test.go`, `runner_test.go` |
| R8 / CA17, CA18 | unitário (`writeAtomic`, nome) + job | `output_test.go`, `runner_test.go` |
| Encoding (Latin-1, BOM) | unitário | `internal/subtitle/decode_test.go` |
| R9 / CA29 | `httptest` imitando `/v1/chat/completions` | `internal/openai/openai_test.go` |
| R10, R11 / CA19, CA20 | `httptest` com serviço real + fakes | `internal/httpapi/translations_test.go` |
| R12 / CA21, CA22 | unitário (`ResolveVideoPath`) + HTTP | `internal/translation/path_test.go`, `translations_test.go` |
| R13 / CA23, CA24 | unitário do serviço com tradutor falso bloqueável | `internal/translation/service_test.go` |
| R14 / CA26 | unitário (`t.Setenv`) | `internal/config/config_test.go` |
| R15 / CA25, CA27 | unitário (arquivo criado `0600`, erro com arquivo:linha) + wiring do `main` (`newHandler(dir)`) | `config_test.go`, `cmd/legarr/main_test.go` |
| R16 / CA28 | ponta a ponta: provedor `httptest` responde 401 ecoando a chave; logs capturados num `slog` em buffer | `cmd/legarr/main_test.go` + `openai_test.go` |
| R17 / CA31 | serviço com tradutor falso que bloqueia no 2º lote | `service_test.go` |
| Invariantes (health, SPA) | testes atuais mantidos | `internal/httpapi/server_test.go` |

## Riscos e mitigação
- **LLM devolve JSON fora do formato ou corta a resposta** → parser tolerante a cerca de código; validação estrita de IDs com 3 tentativas; `batch_size` configurável para reduzir.
- **LLM mexe nos marcadores `<N>`** → reconciliação tolerante (descarta desconhecidos, reanexa os faltantes no fim); nunca falha o job por isso.
- **ASS com variações** (`Format:` com outra ordem, `[V4 Styles]` SSA, CRLF, campos `Text` com vírgulas) → localizar `Text` pela linha `Format:`, preservar o fim de linha original, fixtures reais de anime nos testes.
- **Detecção de encoding errada** (Shift-JIS, por exemplo) → fora de escopo; o fallback para Windows-1252 não falha, no pior caso gera texto estranho. Documentar.
- **Hard link indisponível no sistema de arquivos** → fallback `Stat` + `Rename` com janela de corrida pequena; registrado em log em nível `debug`.
- **gosec** (G304 leitura de caminho variável, G204 subprocesso) → caminhos validados na fronteira; `//nolint:gosec` com justificativa de uma linha em cada ponto.
- **ffmpeg no devbox aumenta o tempo de CI** → cache do devbox já habilitado; o CA30 usa um MKV de 1 s gerado com `lavfi`.
- **Job grande bloqueia a fila** (1 worker) → aceito nesta fatia (spec); o timeout por requisição limita travamentos.

## Rollback
Mudança aditiva: reverter o squash commit do PR remove as rotas, os pacotes e a criação do `config.yaml`. Arquivos `.pt-BR.*` já gravados ficam no disco do usuário (são legendas válidas e reconhecidas pelas *arr); o `config.yaml` criado pode ser apagado à mão. Não há migração de dados.

## Decisões que viram ADR
- → [ADR 0004](../../adr/0004-config-file-yaml.md): biblioteca YAML (`github.com/goccy/go-yaml`) e formato/semântica do `config.yaml` (local, chaves, decodificação estrita, precedência env > arquivo > padrão, criação com `0600`).

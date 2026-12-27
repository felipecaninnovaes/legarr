# Arquitetura

> Só o que **não** é óbvio lendo o código: fronteiras, fluxos, integrações e o porquê. Estrutura de pastas o agente descobre sozinho — não liste aqui.

## Contexto
O legarr roda self-hosted, normalmente num container ao lado do Sonarr e do Radarr, com acesso às mesmas bibliotecas de mídia. Quem usa é a pessoa que administra o servidor de mídia, pela UI web, que segue o visual das *arr. O legarr **não procura** legendas em provedores (isso é do Bazarr): ele **gera** a legenda pt-BR traduzindo outra legenda que o arquivo já tem.

```
Sonarr / Radarr ──webhook / API──▶ legarr ──▶ ffprobe/ffmpeg (ler e extrair faixas)
                                     │   └──▶ provedor de tradução (LLM, API compatível com OpenAI)
                                     └──▶ grava <video>.pt-BR.srt|ass ao lado do vídeo · config.yaml (/config) · SQLite (previsto)
```

## Componentes
Estilo hexagonal: o núcleo não importa adapters; adapters implementam portas declaradas pelo núcleo.

| Componente | Responsabilidade | Depende de |
|---|---|---|
| `internal/translation` (núcleo) | Decidir se falta pt-BR, escolher a legenda de origem, traduzir em lotes validados, gravar sem sobrescrever; fila em memória com 1 worker | só portas (`Prober`, `Translator`) e `internal/subtitle` |
| `internal/subtitle` | Parse e render de SRT e ASS/SSA; separa o texto das tags (marcadores `<N>`) e preserva tempos, cabeçalhos e estilos | stdlib |
| `internal/httpapi` | API JSON em `/api/` e SPA (fallback para `index.html`) | núcleo (interface `Translations`) |
| `internal/config` | `config.yaml` + variáveis `LEGARR_*` ([ADR 0004](adr/0004-config-file-yaml.md)) | `goccy/go-yaml` |
| `internal/ffmpeg` | Adapter da porta `Prober`: lista faixas (`ffprobe`) e extrai SRT/ASS (`ffmpeg`) | binários no `PATH` |
| `internal/openai` | Adapter da porta `Translator`: API *chat completions* compatível com OpenAI | provedor HTTP |
| `cmd/legarr` | Carrega a configuração, liga adapters e núcleo, inicia o worker | todos |
| `web/` | UI React; o build vai para `web/dist`, embutido via `go:embed` | API |
| porta `MediaLibrary` *(prevista)* | Listar e receber eventos de séries e filmes | adapters Sonarr e Radarr |
| porta `Store` *(prevista)* | Jobs, histórico e configuração | adapter SQLite |

## Fluxos principais
**Tradução de um vídeo (`POST /api/translations`):** `httpapi` → `Service.Submit` valida o caminho (resolve symlinks, exige estar em `media_roots`, ser um arquivo regular e ter extensão de vídeo) e deduplica jobs em andamento → fila FIFO em memória → `Runner.Run`:
1. lista as legendas externas `<base>.<tags>.<srt|ass|ssa>` e as faixas embutidas (`Prober.Tracks`);
2. se já houver português (pt, por, pob, pt-BR; não conta pt-PT, forced, imagem nem arquivo vazio) → `skipped`;
3. escolhe a origem pela ordem de `source_languages` (completa > forced/signs, comum > SDH, externa > embutida);
4. lê ou extrai (`Prober.Extract`) e faz o parse com `internal/subtitle`;
5. traduz em lotes (`batch_size`), com as 5 traduções anteriores como contexto; cada resposta precisa ter exatamente um texto por ID, senão há nova tentativa (até 3);
6. grava `<base>.pt-BR.<srt|ass>` em temporário oculto (`.legarr-*.tmp`) + hard link, que nunca sobrescreve um arquivo existente.

O progresso (`translated_cues`/`total_cues`) e o resultado ficam em `GET /api/translations/{id}`. Sem persistência: os jobs se perdem ao reiniciar.

**Vídeo importado/atualizado (previsto):** webhook do Sonarr/Radarr → o mesmo núcleo → registra o job → pede rescan à *arr.

## Integrações externas
| Sistema | Para quê | Como autenticamos | Variáveis de ambiente |
|---|---|---|---|
| Sonarr | Séries e episódios, webhooks | API key (`X-Api-Key`) | `SONARR_URL`, `SONARR_API_KEY` *(previstas)* |
| Radarr | Filmes, webhooks | API key (`X-Api-Key`) | `RADARR_URL`, `RADARR_API_KEY` *(previstas)* |
| Provedor de tradução | Traduzir as legendas | Bearer token (opcional para Ollama); a chave nunca aparece em logs, erros ou respostas | `LEGARR_TRANSLATOR_*` ou `translator.*` no `config.yaml` |
| ffprobe/ffmpeg | Inspecionar e extrair faixas | processo local | — |

Servidor HTTP: `LEGARR_ADDR` (padrão `:6868`). Configuração: `LEGARR_CONFIG_DIR` (padrão `/config`).

## Decisões
Ver [adr/](adr/), em especial [0003](adr/0003-go-react-single-binary-stack.md).

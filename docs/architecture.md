# Arquitetura

> Só o que **não** é óbvio lendo o código: fronteiras, fluxos, integrações e o porquê. Estrutura de pastas o agente descobre sozinho — não liste aqui.

## Contexto
O legarr roda self-hosted, normalmente num container ao lado do Sonarr e do Radarr, com acesso às mesmas bibliotecas de mídia. Quem usa é a pessoa que administra o servidor de mídia, pela UI web, que segue o visual das *arr. O legarr **não procura** legendas em provedores (isso é do Bazarr): ele **gera** a legenda pt-BR traduzindo outra legenda que o arquivo já tem.

```
Sonarr / Radarr ──webhook / API──▶ legarr ──▶ ffprobe/ffmpeg (ler e extrair faixas)
                                     │   └──▶ provedor de tradução (LLM, API compatível com OpenAI)
                                     └──▶ grava <video>.pt-BR.srt ao lado do vídeo · SQLite (/config)
```

## Componentes
Estilo hexagonal: o núcleo não importa adapters; adapters implementam portas declaradas pelo núcleo.

| Componente | Responsabilidade | Depende de |
|---|---|---|
| `internal/httpapi` | API JSON em `/api/` e SPA (fallback para `index.html`) | núcleo (futuro) |
| `web/` | UI React; o build vai para `web/dist`, embutido via `go:embed` | API |
| núcleo *(previsto)* | Decidir se falta pt-BR, escolher a legenda de origem, orquestrar a tradução e preservar os tempos | só portas |
| porta `MediaLibrary` *(prevista)* | Listar e receber eventos de séries e filmes | adapters Sonarr e Radarr |
| porta `SubtitleProbe` *(prevista)* | Listar e extrair faixas de legenda | adapter ffprobe/ffmpeg |
| porta `Translator` *(prevista)* | Traduzir blocos de texto | adapter compatível com OpenAI (Ollama/OpenRouter); outros depois |
| porta `Store` *(prevista)* | Jobs, histórico e configuração | adapter SQLite |

## Fluxos principais
**Vídeo importado/atualizado (previsto):** webhook do Sonarr/Radarr → núcleo consulta as faixas (`ffprobe`) e as legendas externas → se não houver pt-BR, escolhe a melhor origem (ex.: `en`, sem ser forced/SDH quando possível) → extrai (`ffmpeg`) → traduz em lotes, mantendo os tempos e as tags de estilo → grava `<video>.pt-BR.srt` → registra o job → pede rescan à *arr.

## Integrações externas
| Sistema | Para quê | Como autenticamos | Variáveis de ambiente |
|---|---|---|---|
| Sonarr | Séries e episódios, webhooks | API key (`X-Api-Key`) | `SONARR_URL`, `SONARR_API_KEY` *(previstas)* |
| Radarr | Filmes, webhooks | API key (`X-Api-Key`) | `RADARR_URL`, `RADARR_API_KEY` *(previstas)* |
| Provedor de tradução | Traduzir as legendas | Bearer token (opcional para Ollama) | `LEGARR_TRANSLATOR_*` *(previstas)* |
| ffprobe/ffmpeg | Inspecionar e extrair faixas | processo local | — |

Servidor HTTP: `LEGARR_ADDR` (padrão `:6868`).

## Decisões
Ver [adr/](adr/), em especial [0003](adr/0003-go-react-single-binary-stack.md).

# 0001 — Núcleo de tradução de legendas por arquivo

- **Status:** implementada
- **Autor:** Felipe Canin Novaes
- **Data:** 2026-12-27
- **ADRs relacionados:** [0003](../../adr/0003-go-react-single-binary-stack.md), [0004](../../adr/0004-config-file-yaml.md)

## Contexto e problema
Muitos lançamentos, principalmente de anime, não têm legenda em português. Ferramentas como o Bazarr só **procuram** legendas prontas em provedores e não encontram nada. Esses arquivos, porém, quase sempre já trazem uma legenda em outro idioma (em geral inglês), embutida no MKV ou ao lado do vídeo.

Esta spec entrega a parte de maior risco do legarr: dado **um arquivo de vídeo**, decidir se falta legenda em português, escolher a melhor legenda de origem, traduzi-la com um LLM sem quebrar tempos nem estilos e gravar o resultado ao lado do vídeo. A integração com Sonarr/Radarr, a UI e a persistência vêm em specs seguintes e vão reaproveitar este núcleo.

## Objetivos
- Traduzir para pt-BR, sob demanda e via API HTTP, a legenda de origem de um vídeo que ainda não tem português.
- Preservar tempos, número de falas e estilos/tags ASS.
- Nunca destruir dados do usuário: não sobrescrever arquivos nem gravar legenda parcial ou corrompida.

## Fora de escopo
- Integração com Sonarr/Radarr (webhooks, listagem da biblioteca, rescan).
- UI web para disparar ou acompanhar traduções, ou para editar configuração.
- Persistência de jobs (SQLite). A fila vive em memória e se perde ao reiniciar.
- Legendas em imagem (PGS, VobSub, DVB): exigiriam OCR; essas faixas são ignoradas.
- Formatos de texto além de SRT e ASS/SSA (WebVTT, TTML, MicroDVD…).
- Embutir a legenda traduzida dentro do MKV (remux).
- Autenticação da API (assume-se rede local; vem em spec própria).
- Provedores de tradução que não falem a API compatível com OpenAI (DeepL, Claude nativo, LibreTranslate).
- Varredura de diretórios ou processamento em lote de vários vídeos numa requisição.

## Requisitos
| ID | Requisito | Prioridade |
|---|---|---|
| R1 | O sistema deve detectar se um vídeo já tem legenda em português considerando faixas de texto embutidas e arquivos de legenda externos ao lado do vídeo. Contam como português: `pt`, `por`, `pob`, `pt-BR` (sem diferenciar maiúsculas). Não contam: `pt-PT` explícito, faixas marcadas como *forced* e legendas em imagem. | obrigatório |
| R2 | Se o vídeo já tiver português (R1), o job deve terminar como `skipped`, com motivo, sem chamar o tradutor nem gravar arquivo. | obrigatório |
| R3 | O sistema deve escolher a legenda de origem seguindo uma lista ordenada de idiomas configurável (padrão `en, es, ja`). Dentro de um idioma: externa antes de embutida; completa antes de *forced*/*signs & songs*; SDH/CC só se não houver alternativa no mesmo idioma. Só são elegíveis legendas de texto SRT ou ASS/SSA. | obrigatório |
| R4 | Sem legenda de origem elegível, o job deve terminar como `skipped`, com motivo `no_source`. | obrigatório |
| R5 | Legendas embutidas devem ser inspecionadas com `ffprobe` e extraídas com `ffmpeg`, no formato original (SRT ou ASS). | obrigatório |
| R6 | A tradução deve enviar ao provedor **apenas o texto** das falas, em lotes numerados (tamanho configurável, padrão 50), com as falas anteriores como contexto. Tempos, estilos, cabeçalhos ASS e tags de override (`{\...}`) ficam no legarr e são reaplicados ao texto traduzido. | obrigatório |
| R7 | Cada resposta do provedor deve ser validada: um texto para cada ID enviado, sem IDs faltando, extras ou repetidos. Uma resposta inválida ou um erro do provedor gera nova tentativa do lote (até 3 tentativas no total). Esgotadas as tentativas, o job termina como `failed` e nenhum arquivo é gravado. | obrigatório |
| R8 | O resultado deve ser gravado ao lado do vídeo como `<nome-do-vídeo-sem-extensão>.pt-BR.<srt\|ass>`, no mesmo formato da origem, em UTF-8, com escrita atômica (arquivo temporário no mesmo diretório + rename). Arquivo existente nunca é sobrescrito: se o destino já existir, o job termina como `skipped`. | obrigatório |
| R9 | O provedor de tradução deve ficar atrás de uma porta `Translator`. O primeiro adapter fala com a API *chat completions* compatível com OpenAI (Ollama, OpenRouter etc.), com `base_url`, `api_key` (opcional) e `model` configuráveis. | obrigatório |
| R10 | `POST /api/translations` com corpo `{"path": "<caminho absoluto do vídeo>"}` deve validar a entrada, criar um job assíncrono e responder `202` com `{"id", "status", "path"}`. | obrigatório |
| R11 | `GET /api/translations/{id}` deve retornar o job com `status` (`queued`, `running`, `done`, `skipped`, `failed`), `path`, `reason` (para `skipped`/`failed`), `output` (para `done`), `source` (idioma e se era externa/embutida) e os timestamps de criação e conclusão. ID inexistente responde `404`. | obrigatório |
| R12 | O caminho do POST só é aceito se, depois de resolvido (incluindo symlinks), estiver dentro de uma das raízes de mídia configuradas (`media_roots`), existir, for arquivo regular e tiver extensão de vídeo conhecida (`.mkv`, `.mp4`, `.m4v`, `.avi`, `.webm`, `.mov`, `.ts`). Caso contrário: `400` com mensagem, sem criar job. | obrigatório |
| R13 | Jobs são processados por uma fila em memória com 1 worker. Um POST para um vídeo que já tem job `queued` ou `running` responde `200` com o job existente, sem criar outro. | obrigatório |
| R14 | A configuração vem de `$LEGARR_CONFIG_DIR/config.yaml` (padrão do diretório: `/config`). Precedência: variável de ambiente > arquivo > padrão. Chaves: `media_roots`, `source_languages`, `translator.base_url`, `translator.api_key`, `translator.model`, `translator.batch_size`. As variáveis de ambiente equivalentes são `LEGARR_MEDIA_ROOTS` e `LEGARR_SOURCE_LANGUAGES` (listas separadas por vírgula) e `LEGARR_TRANSLATOR_BASE_URL`, `LEGARR_TRANSLATOR_API_KEY`, `LEGARR_TRANSLATOR_MODEL` e `LEGARR_TRANSLATOR_BATCH_SIZE`. | obrigatório |
| R15 | Se o `config.yaml` não existir, o servidor deve criá-lo com os valores padrão e comentários explicativos (permissão `0600`) e subir em modo "não configurado". Enquanto faltar `translator.base_url`, `translator.model` ou `media_roots`, `POST /api/translations` responde `503` com a lista do que falta. YAML inválido ou valor de tipo errado impede o servidor de subir, com erro indicando arquivo e linha. | obrigatório |
| R16 | A `api_key` do tradutor nunca aparece em logs, respostas da API ou mensagens de erro. | obrigatório |
| R17 | O progresso do job (`translated_cues` / `total_cues`) deve aparecer no `GET` enquanto o status for `running`. | desejável |

## Critérios de aceite
Cada critério vira pelo menos um teste. "Tradutor falso" é uma implementação de `Translator` controlada pelo teste.

**Detecção (R1, R2)**
- **CA1 (R1, R2)** — Dado um vídeo com o arquivo `video.pt-BR.srt` ao lado, quando o job roda, então termina `skipped` com motivo `already_has_portuguese`, e o tradutor falso não é chamado.
- **CA2 (R1)** — Dado um vídeo cuja única legenda portuguesa é uma faixa embutida com language `por` e disposition *forced*, quando o job roda, então ela não conta como português e o fluxo segue para a escolha da origem.
- **CA3 (R1)** — Dado um vídeo cuja única legenda portuguesa é `video.pt-PT.srt`, quando o job roda, então ela não conta como português.
- **CA4 (R1)** — Dado um vídeo com faixa embutida de language `pob` ou `pt` (texto, não forced), quando o job roda, então termina `skipped` com `already_has_portuguese`.

**Escolha da origem (R3, R4)**
- **CA5 (R3)** — Dado `source_languages = [en, es]` e um vídeo com faixa embutida `spa` e arquivo `video.en.srt`, quando o job roda, então a origem escolhida é `video.en.srt` (idioma tem prioridade sobre o tipo).
- **CA6 (R3)** — Dado um vídeo com `video.en.srt` e uma faixa embutida `eng` do tipo ASS, quando o job roda, então a origem é a externa.
- **CA7 (R3)** — Dado um vídeo com duas faixas `eng`, uma com título "Signs & Songs"/forced e outra completa, quando o job roda, então a origem é a completa.
- **CA8 (R3)** — Dado um vídeo cujas únicas faixas `eng` são uma SDH e uma comum, quando o job roda, então a origem é a comum. Dado um vídeo com só a SDH, então a origem é a SDH.
- **CA9 (R3, R4)** — Dado um vídeo com uma única faixa `eng` em PGS (imagem), quando o job roda, então termina `skipped` com `no_source`.
- **CA10 (R4)** — Dado um vídeo sem nenhuma legenda, quando o job roda, então termina `skipped` com `no_source`.

**Tradução e integridade (R6, R7)**
- **CA11 (R6)** — Dado um SRT de 120 falas e `batch_size = 50`, quando o job roda, então o tradutor falso recebe 3 lotes (50, 50, 20) com IDs sequenciais, e cada lote a partir do segundo inclui as últimas falas do lote anterior como contexto.
- **CA12 (R6)** — Dado um ASS com a fala `{\an8}{\i1}Hello{\i0} there\Nfriend`, quando é traduzido, então o tradutor recebe só o texto, sem as tags `{\...}`, e o arquivo gerado mantém `{\an8}` e as tags de itálico com o texto traduzido, além do cabeçalho `[Script Info]`/`[V4+ Styles]` e dos tempos idênticos aos da origem.
- **CA13 (R6, R8)** — Dado qualquer origem traduzida, quando o arquivo é gravado, então o número de falas e todos os tempos de início/fim são idênticos aos da origem.
- **CA14 (R7)** — Dado um tradutor falso que omite um ID na 1ª tentativa e responde certo na 2ª, quando o job roda, então termina `done`.
- **CA15 (R7)** — Dado um tradutor falso que devolve IDs extras em todas as tentativas, quando o job roda, então o lote é tentado exatamente 3 vezes, o job termina `failed` com motivo explicando a validação, e nenhum arquivo `.pt-BR.*` (nem temporário) fica no diretório.
- **CA16 (R7)** — Dado um tradutor falso que retorna erro (ex.: HTTP 500 do provedor) em todas as tentativas, quando o job roda, então termina `failed` sem gravar arquivo.

**Saída (R8)**
- **CA17 (R8)** — Dado `Show S01E01.mkv` com origem SRT, quando o job termina, então existe `Show S01E01.pt-BR.srt` em UTF-8 ao lado do vídeo; com origem ASS, `Show S01E01.pt-BR.ass`.
- **CA18 (R8)** — Dado que `video.pt-BR.ass` já existe mas não é detectado como português (ex.: arquivo vazio/ilegível), quando o job tentaria gravar, então termina `skipped` com motivo `output_exists`, e o arquivo existente fica intacto.

**API e validação (R10–R13)**
- **CA19 (R10, R11)** — Dado um caminho válido, quando faço `POST /api/translations`, então recebo `202` com `id` e `status: queued`; e `GET /api/translations/{id}` acaba retornando `done` com `output` e `source`.
- **CA20 (R11)** — Quando faço `GET /api/translations/inexistente`, então recebo `404`.
- **CA21 (R12)** — Dado `media_roots = [/media]`, quando faço POST com `/etc/passwd`, `/media/../etc/passwd`, um symlink dentro de `/media` apontando para fora, um diretório, um arquivo inexistente ou `/media/notes.txt`, então cada um recebe `400` e nenhum job é criado.
- **CA22 (R12)** — Quando faço POST com corpo inválido (JSON malformado, `path` ausente, vazio ou relativo), então recebo `400`.
- **CA23 (R13)** — Dado um job `queued` ou `running` para `/media/a.mkv`, quando faço outro POST com o mesmo caminho (inclusive por um symlink que resolve para ele), então recebo `200` com o mesmo `id`.
- **CA24 (R13)** — Dados dois POSTs para vídeos diferentes, então os jobs rodam um de cada vez, na ordem de chegada.

**Configuração (R14–R16)**
- **CA25 (R15)** — Dado um `LEGARR_CONFIG_DIR` vazio, quando o servidor sobe, então cria `config.yaml` com permissão `0600` e os valores padrão comentados; `GET /api/health` responde `200`; e `POST /api/translations` responde `503` listando `translator.base_url`, `translator.model` e `media_roots`.
- **CA26 (R14)** — Dado `config.yaml` com `translator.model: a` e `LEGARR_TRANSLATOR_MODEL=b`, quando a configuração é carregada, então o modelo efetivo é `b`. Dado `LEGARR_MEDIA_ROOTS=/tv,/movies`, então `media_roots = [/tv, /movies]`.
- **CA27 (R15)** — Dado um `config.yaml` com YAML inválido ou `batch_size: "abc"`, quando o servidor sobe, então ele encerra com código ≠ 0 e uma mensagem que cita o arquivo e a linha.
- **CA28 (R16)** — Dado `translator.api_key: sk-segredo` e um provedor que responde 401, quando o job falha, então `sk-segredo` não aparece nos logs, no `reason` do job nem em nenhuma resposta da API.

**Adapter OpenAI e integração**
- **CA29 (R9)** — Dado um servidor HTTP falso (`httptest`) que imita `/v1/chat/completions`, quando o adapter traduz um lote, então envia `model` e as mensagens corretas (com `Authorization: Bearer <key>` só se houver `api_key`) e interpreta a resposta como textos por ID.
- **CA30 (R5, R8)** — Dado um MKV pequeno gerado no teste com `ffmpeg` (faixa de vídeo mínima e legenda SRT `eng` embutida) e o tradutor falso, quando o fluxo completo roda, então `<nome>.pt-BR.srt` é criado com as falas "traduzidas" pelo falso e os tempos originais. O teste é pulado com aviso se o `ffmpeg` não estiver disponível; no CI ele está.
- **CA31 (R17)** — Dado um job em andamento com 120 falas, depois do primeiro lote concluído, então o `GET` mostra `translated_cues: 50, total_cues: 120`.

## Casos de borda e erros
- **Entrada vazia, nula ou inválida:** corpo vazio, `path` relativo, caminho com `..`, caminho com caracteres não UTF-8 → `400` (CA21, CA22). Legenda de origem sem falas → `skipped` com `empty_source`. SRT/ASS malformado → `failed` com `parse_error` e a linha.
- **Encoding da origem:** SRT externo em Latin-1/Windows-1252 ou com BOM UTF-8 deve ser lido corretamente; a saída é sempre UTF-8 sem BOM.
- **Falha de dependência externa:** `ffprobe`/`ffmpeg` ausente ou falhando → `failed` com motivo claro (sem derrubar o servidor). Provedor fora do ar ou com timeout → retry do lote (R7) e depois `failed`. Timeout por requisição ao provedor: configurável, padrão 120 s.
- **Concorrência e repetição:** POST duplicado durante o job → job existente (CA23). POST depois de `done` → novo job, que termina `skipped` (`already_has_portuguese`), porque o `.pt-BR` gerado agora conta. Reiniciar o servidor no meio de um job → o job some (sem persistência) e nenhum temporário pode ficar visível como `.pt-BR.*` válido.
- **Escrita:** diretório sem permissão de escrita → `failed` com `write_error`. O temporário usa um nome que não é reconhecido como legenda (ex.: `.legarr-*.tmp`) e é removido em qualquer falha.
- **Faixas com language `und` ou sem tag:** não são elegíveis como origem nem contam como português (ver questões em aberto).

## Invariantes (o que não pode mudar)
- `GET /api/health` e o fallback da SPA continuam como estão.
- O legarr **nunca** modifica, renomeia ou apaga o vídeo nem legendas existentes; só cria arquivos novos `.pt-BR.*`.
- Nenhuma legenda parcial é gravada (tudo ou nada por job).
- O núcleo não importa adapters (`internal/httpapi`, ffmpeg, OpenAI, config); depende só de portas.
- Segredos não aparecem em logs nem em respostas.

## Restrições
- **Segurança:** caminho validado na fronteira (R12). `ffmpeg`/`ffprobe` chamados com `exec.CommandContext` e argumentos separados, nunca via shell. `config.yaml` com `0600`. Corpo do POST limitado (ex.: 4 KiB).
- **Testes sem rede:** unitários usam tradutor falso e `httptest`; nenhum teste chama um LLM real. O teste manual com Ollama fica documentado no README.
- **Dependências:** ler YAML exige biblioteca externa (não há YAML na stdlib); a escolha e o formato do arquivo serão registrados num ADR no `/plan`. O CI precisa de `ffmpeg` no devbox para o CA30.
- **Custo e desempenho:** um episódio de anime típico (~300–400 falas) deve gerar até ~8 chamadas ao provedor com `batch_size = 50`. Sem paralelismo de lotes nesta fatia.
- **Compatibilidade:** os nomes `.pt-BR.srt`/`.pt-BR.ass` seguem a convenção que Sonarr, Radarr, Plex e Jellyfin reconhecem.

## Questões em aberto
- [ ] Faixas embutidas sem tag de idioma (`und`) poderiam ser elegíveis via detecção de idioma do texto? (Proposta: não nesta fatia.)
- [ ] O prompt de tradução deve ter instruções específicas para anime (manter honoríficos como *-san*/*-kun*, nomes próprios, gírias)? Configurável pelo usuário? (Proposta: prompt fixo e razoável agora; customização numa spec futura.)
- [ ] Quantas falas anteriores usar como contexto em cada lote (proposta: 5)? Decidir no `/plan`.
- [ ] Biblioteca YAML (`gopkg.in/yaml.v3` está arquivada; alternativas: `github.com/goccy/go-yaml`, `sigs.k8s.io/yaml`) → ADR no `/plan`.

## Histórico de mudanças
| Data | Mudança | Motivo |
|---|---|---|
| 2026-12-27 | Criação e aprovação | — |
| 2026-12-27 | Link para o ADR 0004 nos metadados | ADR da biblioteca YAML e do formato do `config.yaml`, criado no `/plan` |
| 2026-12-28 | Status → implementada | PR #3 mergeado e publicado na release `v0.1.0`; o status não tinha sido atualizado na época |

# 0004 — Configuração em `config.yaml` lida com `goccy/go-yaml`

- **Status:** aceito
- **Data:** 2026-12-27
- **Decisores:** Felipe Canin Novaes

## Contexto
A [spec 0001](../specs/0001-file-translation-core/spec.md) (R14, R15) define que a configuração vem de `$LEGARR_CONFIG_DIR/config.yaml`, com variáveis de ambiente por cima. Quem instala espera o padrão das *arr: um diretório `/config` montado no container e um arquivo editável à mão. O arquivo vira contrato público, porque usuários vão editá-lo e versões futuras precisam continuar lendo. Isso torna a decisão difícil de reverter.

Forças em jogo:
- A stdlib não lê YAML; é preciso uma dependência externa, com licença compatível com MIT e manutenção ativa.
- O CA27 exige que um YAML inválido **ou um valor de tipo errado** (ex.: `batch_size: "abc"`) impeça o servidor de subir, com uma mensagem que cite o arquivo e a linha.
- O R15 exige criar o arquivo com valores padrão **comentados**, com permissão `0600`, porque ele guarda a `api_key` do provedor.
- `gopkg.in/yaml.v3`, a escolha histórica, está arquivado.

## Opções consideradas
1. **`github.com/goccy/go-yaml`**: parser YAML puro em Go, MIT, com releases ativas. Prós: erros de sintaxe e de tipo trazem linha, coluna e o trecho do arquivo; tem modo estrito (`DisallowUnknownField`) que também aponta a linha. Contras: API um pouco diferente da do `yaml.v3`, o que pesa pouco porque só `internal/config` usa.
2. **`go.yaml.in/yaml/v3`**: fork do `yaml.v3` mantido pela organização YAML (Apache-2.0/MIT). Prós: API conhecida, compatível com MIT. Contras: o erro de tipo traz a linha, mas sem coluna nem trecho do arquivo, o que ajuda menos quem edita o arquivo à mão.
3. **`sigs.k8s.io/yaml`**: converte YAML em JSON e decodifica com `encoding/json`. Contras: o erro de tipo vem do JSON e perde a linha do YAML, o que viola o CA27.
4. **Outro formato (TOML, JSON ou só variáveis de ambiente)**. Contras: a spec aprovada fixou YAML. JSON não aceita comentários, o que impede o modelo comentado do R15. Só variáveis de ambiente não servem para listas longas (`media_roots`) nem para a futura edição pela UI.

## Decisão
Escolhemos **`github.com/goccy/go-yaml`** porque é a opção que melhor cumpre o CA27, com erros que mostram linha, coluna e trecho, e porque tem licença MIT e manutenção ativa. O `go.yaml.in/yaml/v3` fica como substituto se a biblioteca for abandonada: o uso fica isolado em `internal/config`, então a troca não afeta o resto do código.

O formato e a semântica do arquivo, que são o contrato público:
- **Local:** `$LEGARR_CONFIG_DIR/config.yaml`. O diretório padrão é `/config`.
- **Chaves desta versão:** `media_roots` (lista de caminhos absolutos), `source_languages` (lista, padrão `[en, es, ja]`), `translator.base_url`, `translator.api_key`, `translator.model`, `translator.batch_size` (padrão `50`) e `translator.timeout` (duração no formato Go, padrão `120s`).
- **Precedência:** variável de ambiente > arquivo > padrão. As variáveis são `LEGARR_MEDIA_ROOTS` e `LEGARR_SOURCE_LANGUAGES` (listas separadas por vírgula) e `LEGARR_TRANSLATOR_BASE_URL`, `LEGARR_TRANSLATOR_API_KEY`, `LEGARR_TRANSLATOR_MODEL`, `LEGARR_TRANSLATOR_BATCH_SIZE` e `LEGARR_TRANSLATOR_TIMEOUT`.
- **Decodificação estrita:** YAML inválido, valor de tipo errado ou **chave desconhecida** impedem o servidor de subir, com uma mensagem que cita o arquivo e a linha.
- **Arquivo ausente:** o servidor cria um modelo com os valores padrão e comentários explicativos, com permissão `0600` e sem sobrescrever (`O_EXCL`), e sobe em modo "não configurado".
- **O legarr nunca reescreve o arquivo** depois de criá-lo. Edições do usuário e comentários ficam intactos.

## Consequências
- ✅ Mensagens de erro acionáveis para quem edita o arquivo à mão.
- ✅ Erros de digitação nas chaves são pegos na subida, em vez de ignorados em silêncio.
- ✅ A biblioteca fica isolada em `internal/config`, então pode ser trocada sem afetar o resto.
- ⚠️ Uma dependência externa nova.
- ⚠️ O modo estrito torna remover ou renomear uma chave numa versão futura uma **mudança incompatível**. Remoções precisam de um período em que a chave antiga é aceita com aviso.
- ⚠️ Rodar uma versão mais antiga do legarr com um arquivo que tem chaves novas falha na subida. Isso é aceitável, porque downgrade não é um fluxo suportado.
- ⚠️ Quando a UI passar a editar a configuração, vai ser preciso decidir se ela grava no YAML (preservando comentários) ou numa fonte separada. Isso fica para um ADR futuro.

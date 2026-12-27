# 0005 — Instâncias do Sonarr/Radarr só no `config.yaml`, com token de webhook por instância

- **Status:** aceito
- **Data:** 2026-12-27
- **Decisores:** Felipe Canin Novaes

## Contexto
A [spec 0002](../specs/0002-arr-webhooks/spec.md) (R1) liga o legarr a várias instâncias nomeadas do Sonarr e do Radarr. Cada uma tem `url`, `api_key`, um `webhook_token` e uma lista de `path_mappings`. O [ADR 0004](0004-config-file-yaml.md) fixou como contrato público que cada chave do `config.yaml` tem uma variável de ambiente `LEGARR_*` que a sobrepõe. Esta é a primeira configuração que não cabe nesse modelo: é uma lista de objetos, com listas aninhadas e dois segredos por item.

Forças em jogo:
- Quem roda em container costuma preferir variáveis de ambiente, mas o padrão das *arr é um `/config` montado com um arquivo editável.
- Uma lista de tamanho variável em variáveis de ambiente pede nomes com índice (`LEGARR_INSTANCES_0_URL`), que são difíceis de escrever, de validar e de apontar no erro (CA2 exige arquivo e linha).
- O webhook é a primeira rota que recebe chamadas de outro sistema sem passar pela UI. Ela precisa de autenticação antes de existir a spec de autenticação geral.
- O formulário *Connect → Webhook* das *arr oferece usuário e senha (Basic auth) e cabeçalhos extras. Não tem campo próprio para token.

## Opções consideradas
1. **Só no `config.yaml`.** Prós: uma lista de objetos é natural em YAML; o erro cita a linha; mantém a decodificação estrita do 0004. Contras: quebra a regra "toda chave tem variável" e exige montar o arquivo em quem só usa variáveis.
2. **Variáveis com índice** (`LEGARR_INSTANCES_<n>_<CAMPO>`, `..._PATH_MAPPINGS_<m>_FROM`). Prós: segue o 0004 ao pé da letra. Contras: ruim de usar, buracos na numeração são ambíguos, não há linha para citar no erro.
3. **Uma variável com JSON** (`LEGARR_INSTANCES='[...]'`). Prós: cabe numa variável. Contras: JSON sem comentários, escapamento difícil em `compose`, erro sem a linha do arquivo, e o segredo fica no ambiente do processo junto com o resto.
4. **Instância única por tipo via variáveis** (`SONARR_URL`, `SONARR_API_KEY`, como o `architecture.md` previa). Prós: simples. Contras: não atende o objetivo de várias instâncias (Sonarr para séries e outro para anime).

Para a autenticação do webhook:
- **a. Token por instância como senha do Basic auth.** É nativo no formulário da *arr, não aparece na URL nem em logs de proxy, e cada instância pode ser revogada sozinha.
- **b. Token na query string.** Vaza em logs de proxy e no histórico.
- **c. A API key global do legarr.** Ainda não existe, e uma chave vazada daria acesso a toda a API.

## Decisão
Escolhemos a opção **1, só no `config.yaml`**, e a **a, token por instância como senha do Basic auth**. Uma lista de objetos com segredos só tem forma legível e validável com linha num arquivo, e o Basic auth é o mecanismo que a *arr já oferece.

O formato, que é contrato público e se soma ao do 0004:
- **Chave:** `instances`, uma lista. Cada item tem `name` (único, `[a-z0-9-]+`, usado na URL `/api/webhooks/{name}`), `type` (`sonarr` | `radarr`), `url` (http/https), `api_key`, `webhook_token` (opcional: sem ele o webhook daquela instância responde sempre `401`) e `path_mappings` (lista de `{from, to}`, caminhos absolutos).
- **Sem variável de ambiente.** `instances` é a exceção à precedência "variável > arquivo > padrão" do 0004. Ausente = lista vazia.
- **Validação estrita** como no 0004: valor inválido, nome repetido ou tipo desconhecido impedem a subida, com erro que cita arquivo e linha.
- **Segredos:** `api_key` e `webhook_token` nunca aparecem em logs, respostas ou erros.
- **Autenticação:** o usuário do Basic auth é ignorado; a senha é comparada em tempo constante com o `webhook_token`. Quando vier a autenticação geral da API, o webhook mantém o token próprio por instância.

## Consequências
- ✅ Várias instâncias, com mapeamentos de caminho, num formato legível e com erros que apontam a linha.
- ✅ Revogar o acesso de uma *arr é trocar ou apagar o `webhook_token` dela, sem afetar as outras.
- ⚠️ Quem configura o legarr só por variáveis de ambiente precisa montar um `config.yaml` para usar as *arr.
- ⚠️ A regra do 0004 deixa de valer para todas as chaves: cada chave nova precisa dizer se tem variável.
- ⚠️ Se um dia vierem variáveis para as instâncias, é preciso definir como elas se combinam com a lista do arquivo (substituir ou mesclar por `name`) num ADR novo.
- ⚠️ O token trafega em Basic auth: sem HTTPS (proxy reverso) entre a *arr e o legarr, ele passa em texto claro na rede local.

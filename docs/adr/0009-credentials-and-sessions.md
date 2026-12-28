# 0009 — Credenciais, sessões e recuperação de acesso

- **Status:** aceito
- **Data:** 2026-12-28
- **Decisores:** Felipe Canin Novaes

## Contexto
A [spec 0005](../specs/0005-authentication/spec.md) dá ao legarr uma conta única com senha, sessões que sobrevivem a reinícios e uma API key que a UI mostra. O formato gravado fica no banco de quem instala, e trocar de esquema depois pode desconectar ou trancar pessoas do lado de fora. O banco fica em trava exclusiva enquanto o legarr roda ([ADR 0008](0008-sqlite-driver-and-migrations.md)), então nenhum outro processo pode apagar a conta nesse momento.

## Opções consideradas
**Hash de senha**
1. **PBKDF2-HMAC-SHA256** da stdlib (`crypto/pbkdf2`), 600 mil iterações. Prós: sem dependência; 78 ms em um Ryzen 7 5700X. Contras: resiste menos a ataques com GPU.
2. **argon2id** (`golang.org/x/crypto`). Prós: usa muita memória, o que encarece o ataque com GPU. Contras: dependência nova.

**Sessões**
1. **Token aleatório, com a linha da sessão no banco.** Prós: sair e trocar a senha valem na hora. Contras: uma leitura no banco por requisição.
2. **Token assinado (JWT).** Contras: encerrar uma sessão exige uma lista no servidor, que é o que o token queria evitar.

**Recuperação com o legarr rodando**
1. **Arquivo de pedido em `/config`**, consumido na subida. Prós: funciona igual com o servidor parado. Contras: só vale depois de reiniciar.
2. **Rota ou sinal.** Contras: mais superfície de ataque para algo raro.

## Decisão
- **Senha:** PBKDF2-HMAC-SHA256, 600 mil iterações, sal de 16 bytes, gravada como `$pbkdf2-sha256$i=600000$<sal>$<hash>` (base64 sem preenchimento). O algoritmo e os parâmetros vão junto, para poderem mudar sem invalidar as contas.
- **Sessões:** token de `crypto/rand.Text()` no cookie, e só o SHA-256 dele no banco.
- **API key:** legível no banco, porque a UI precisa mostrá-la. O arquivo tem permissão `0600`.
- **Recuperação:** `legarr reset-auth` cria `$LEGARR_CONFIG_DIR/reset-auth.request`. Na subida seguinte, o legarr apaga a conta e as sessões e remove o arquivo.

O argon2id perdeu porque só ataca o hash quem já leu o banco, e quem o leu já tem a API key.

## Consequências
- ✅ Nenhuma dependência nova.
- ✅ Sair, sair de todos e trocar a senha encerram sessões imediatamente.
- ✅ Quem lê o banco não obtém a senha nem um cookie válido.
- ⚠️ Quem lê o banco, ou um backup do `/config`, obtém a API key. Se o backup vazar, renove a chave.
- ⚠️ Quem pode escrever em `/config` pode reabrir o primeiro acesso. Essa pessoa já controla o legarr.
- ⚠️ As iterações precisam ser revistas com o tempo.

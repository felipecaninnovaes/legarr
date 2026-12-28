# 0008 — SQLite com `modernc.org/sqlite` e migrações próprias

- **Status:** aceito
- **Data:** 2026-12-28
- **Decisores:** Felipe Canin Novaes

## Contexto
O [ADR 0003](0003-go-react-single-binary-stack.md) escolheu SQLite em `LEGARR_CONFIG_DIR`, mas deixou o driver em aberto. A [spec 0004](../specs/0004-job-persistence-activity/spec.md) passa a guardar os jobs e exige um binário com `CGO_ENABLED=0` para `linux/amd64` e `linux/arm64`, migrações atômicas e um banco que nunca é apagado nem recriado sozinho. O arquivo fica na máquina de quem instala, e versões futuras precisam continuar a lê-lo. Por isso a decisão é difícil de reverter.

## Opções consideradas
**Driver**
1. **`modernc.org/sqlite`**: SQLite traduzido de C para Go, BSD-3-Clause, versão v1.x. Prós: API estável, funciona com `database/sql`. Contras: mais dependências indiretas.
2. **`github.com/ncruces/go-sqlite3`**: SQLite traduzido de Wasm para Go, MIT. Prós: menos dependências. Contras: ainda em v0.x; o programa mínimo ficou cerca de 0,8 MB maior.
3. **`github.com/mattn/go-sqlite3`**: descartado, porque exige CGO.

**Migrações**
1. **Código próprio** com `PRAGMA user_version` e arquivos SQL embutidos. Prós: poucas linhas, sem dependência. Contras: sem migração reversa.
2. **`pressly/goose`**: recursos completos, inclusive reversão. Contras: uma dependência para um banco de uma tabela.

## Decisão
Escolhemos **`modernc.org/sqlite` com migrações próprias**, pela API estável e por não precisar de outra dependência para migrar.

- **Local:** `$LEGARR_CONFIG_DIR/legarr.db`, criado com permissão `0600`.
- **Versão do esquema:** fica em `PRAGMA user_version`. Cada migração roda em uma transação que também atualiza esse número. Migração publicada não é editada; mudanças entram em uma nova.
- **Versão maior que a conhecida, ou arquivo inválido:** o legarr não sobe e não altera o arquivo.
- **Acesso:** uma conexão, `locking_mode=EXCLUSIVE`, `synchronous=FULL` e journal `DELETE`.
- **Isolamento:** só `internal/sqlite` conhece o driver e o SQL. O núcleo usa a porta `Store`.

## Consequências
- ✅ Continua um binário único, sem CGO, com compilação cruzada simples.
- ✅ Parado de forma limpa, o banco é um arquivo só, fácil de copiar.
- ✅ Um segundo processo no mesmo banco falha na subida, em vez de executar jobs em dobro.
- ✅ O driver pode ser trocado sem mudar o formato do arquivo nem o núcleo.
- ⚠️ O banco não pode ser consultado por outra ferramenta com o legarr rodando, e o backup exige pará-lo.
- ⚠️ Não há migração reversa: para voltar a uma versão com esquema anterior, é preciso restaurar um backup.
- ⚠️ `/config` precisa ficar em disco local, porque as travas do SQLite não são confiáveis em NFS/SMB.
- ⚠️ Novas dependências indiretas para acompanhar.

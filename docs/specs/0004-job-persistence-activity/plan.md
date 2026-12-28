# 0004 — Plano técnico

- **Spec:** [spec.md](spec.md)
- **Status:** aprovado

## Abordagem
O núcleo ganha a porta `Store`, implementada por um adapter novo, `internal/sqlite`. O `Service` continua dono da fila: os jobs **ativos** ficam em memória e são espelhados no banco a cada mudança de estado; os **terminados** ficam só no banco. `internal/httpapi` expõe a listagem e as ações, e `web/` ganha a primeira tela. São dois PRs: T1 a T9 (persistência e API) e T10 a T15 (UI).

**Banco (R1, R8, R9).** `sqlite.Open(ctx, path)`:
1. abre o arquivo com `os.OpenFile(O_RDWR|O_CREATE, 0600)` e o fecha: cria com a permissão certa e detecta falta de permissão;
2. abre o `database/sql` com uma única conexão, `locking_mode=EXCLUSIVE`, `synchronous=FULL` e o journal padrão (`DELETE`). A trava exclusiva impede um segundo processo no mesmo banco. Sem WAL, o banco parado é um arquivo só, o que simplifica o backup;
3. lê `PRAGMA user_version` antes de qualquer escrita. Versão maior que a conhecida → erro, com o arquivo intacto. Depois roda `quick_check`;
4. aplica as migrações `migrations/NNNN_*.sql` (`go:embed`), cada uma em uma transação que também grava o `user_version`.

Todo erro cita o caminho. O banco abre **mesmo sem configuração completa**, porque o CA1 parte de um diretório vazio.

**Esquema.** Uma tabela `jobs` (`STRICT`), com `seq INTEGER PRIMARY KEY AUTOINCREMENT` como ordem da fila, os campos de `translation.Job` em colunas (`source_*`, `trigger_*`, `rescan_*`), `interruptions` e datas em nanossegundos Unix. Dois índices parciais: `UNIQUE(path)` nos não terminados, que garante no banco um job ativo por vídeo, e `(finished_at DESC, seq DESC)` nos terminados, para a listagem.

**Fila e retomada (R2–R7).**
- **Ordem:** o job em andamento sempre tem o menor `seq` entre os ativos. Voltar "à frente da fila" é só regravá-lo como `queued`, sem coluna de posição.
- **Submissão:** `submit` (`internal/translation/service.go:119`) grava antes de pôr na fila. Se um webhook adota um job manual, o `trigger` também é gravado antes da resposta. As gravações usam `context.WithoutCancel`, para um cliente que desconecta não deixar banco e memória diferentes.
- **Subida:** `NewService` lê os não terminados. `running` soma 1 em `interruptions` e volta a `queued`; ao chegar a 3, termina `failed`/`interrupted`. Os rescans `pending` são pedidos pelo worker antes do primeiro job.
- **Encerramento limpo:** se o contexto do worker acabou e o resultado é `failed`, o job volta a `queued` com o progresso zerado e sem contar interrupção. `Run` passa a conferir `ctx.Err()` antes de pegar o próximo job; hoje não confere (`service.go:159`) e entraria em laço com o job devolvido.
- **Revalidação:** `process` chama `ResolveVideoPath` antes do runner. Erro, ou um resultado diferente do caminho gravado, vira `failed`/`invalid_path`.
- **Falha ao gravar o resultado:** vai para o log, e o job terminado fica em memória para o `GET` por ID responder certo. A gravação é tentada de novo depois do job seguinte e no encerramento.

**Ordem no `main`.** `run` (`cmd/legarr/main.go:54`) muda em três pontos, porque hoje um job seria marcado como interrompido sem ter havido queda:
- abre a porta TCP antes de ler a fila, para uma porta ocupada não iniciar jobs;
- em qualquer saída, inclusive erro do servidor ou estouro dos 10 s do `Shutdown`, cancela e espera o worker;
- fecha o banco por último.

**Cancelar, repetir, apagar (R11–R13).** Cada execução tem um contexto próprio. Cancelar um job na fila grava `canceled` e o remove dela. Em andamento, marca o job e cancela o contexto: `done` continua `done`, e qualquer outro resultado vira `canceled`. O runner confere o contexto imediatamente antes de pôr a legenda no lugar (`output.go:58`). `Retry` lê o job antigo e chama o mesmo `submit`, com o `trigger` herdado. `Delete` só apaga terminados, com a condição também no SQL.

**API (R10, R14, R15).** Handlers novos em `translations.go`, reaproveitando `available`, `newJobResponse` e `writeSubmitted`. A proteção de origem é a `http.CrossOriginProtection` da stdlib, só nas rotas que alteram `/api/translations`, com `403` em JSON. Contra DNS rebinding, `host.go` confere o `Host` em todas as rotas de `/api/translations`; nomes públicos precisam estar na variável `LEGARR_ALLOWED_HOSTS` (o `config.yaml` não ganha chaves). O webhook fica de fora, pois já tem token.

**UI (R16–R22).**
- **Rotas:** um `router.ts` próprio de cerca de 40 linhas (History API + `useSyncExternalStore`), porque são duas rotas fixas.
- **Estilo:** CSS Modules, que o Vite já traz, e variáveis CSS para o tema escuro. Nenhuma dependência nova no frontend.
- **Dados:** `api.ts` tipado, com `ApiError{status, missing}`, e o hook `usePolling`: 5 s, pausa com a aba oculta, `refresh()` após ações, descarte de respostas atrasadas e os últimos dados mantidos em caso de erro.
- **Diálogos:** `<dialog>` nativo, que já cuida de foco e `Esc`. O jsdom 31 não implementa `showModal`, então o `test-setup.ts` ganha um substituto mínimo.

## Medições
Spike descartável com `modernc.org/sqlite` v1.64.0 e 50 mil jobs, em um esquema reduzido:

| O quê | Resultado |
|---|---|
| Página de 50 + total | 2,7 ms (primeira) e 5,7 ms (última); limite da spec: 200 ms |
| Uma gravação com `FULL` | 2,7 ms |
| `quick_check` | 10 ms |
| Arquivo inválido ou de versão maior | erro, com o arquivo intacto |
| Segundo acesso ao banco aberto | `database is locked` |
| Programa mínimo, amd64/arm64 | 6,4/6,3 MB (`ncruces`: 7,3/7,1 MB) |

## Alternativas descartadas
| Alternativa | Por que não |
|---|---|
| `ncruces/go-sqlite3` | Também é Go puro, MIT e com menos dependências, mas está em v0.x. Fica como substituto: só `internal/sqlite` conhece o driver. |
| `goose` para migrações | Dependência a mais para o que `user_version` e uma transação resolvem em poucas linhas. |
| Modo WAL | Ajuda leituras concorrentes, que não temos, e deixa arquivos `-wal`/`-shm` que um backup por cópia pode esquecer. |
| Fila só no banco, sem memória | Gravaria o progresso a cada lote e espalharia o estado do job em andamento. |
| `react-router` ou `wouter` | Duas rotas fixas não justificam a dependência. Reavaliar quando houver rotas com parâmetros. |
| TanStack Query | Só há um padrão de consulta; o hook cobre R20 e R21. |

## Mudanças
| Módulo / arquivo | Mudança | Requisitos |
|---|---|---|
| `internal/sqlite/` (novo) | abertura, migrações e porta `Store` | R1, R8, R9 |
| `internal/translation/{ports,service,runner,output}.go` | `Store`, retomada, cancelar, repetir, apagar, listar; `canceled`, `interrupted`, `invalid_path` | R1–R7, R10–R13 |
| `internal/httpapi/{server,translations}.go` | rotas novas e proteção de origem | R2, R10–R15 |
| `cmd/legarr/main.go` | abre o banco, ordem de subida e de encerramento | R1, R4, R8 |
| `docker/smoke-test.sh` | dono e permissão do `legarr.db` | R1 |
| `web/src/` | estrutura visual, rotas, Fila, Histórico, formulário | R16–R22 |
| `README.md`, `CHANGELOG.md`, `docs/architecture.md` | persistência, backup, disco local, aviso de rede, UI | — |

## Contratos alterados
- **HTTP:** cinco rotas novas (R10 a R13). Em `POST /api/translations`, passa a existir o `403` para navegador de outra origem. As rotas de `/api/translations`, inclusive as que já existiam, respondem `403` a um `Host` público desconhecido. O resto é aditivo: status `canceled` e motivos `interrupted` e `invalid_path`.
- **Disco:** `legarr.db` em `$LEGARR_CONFIG_DIR`. As migrações só avançam.
- **Go (interno):** os métodos do `Service` passam a receber `context.Context`, e `NewService` recebe o `Store` e pode falhar.

## Estratégia de teste
| Requisito / CA | Tipo de teste | Onde |
|---|---|---|
| R1, R8, R9 / CA1, CA9, CA10 | adapter com arquivo real | `internal/sqlite/open_test.go` |
| R1 / CA2 (campos) | adapter: ida e volta de todos os campos | `internal/sqlite/store_test.go` |
| R2–R7 / CA3–CA8 | núcleo com `Store` falso | `internal/translation/persistence_test.go` |
| R11–R13 / CA14–CA20 | núcleo com runner falso e HTTP | `internal/translation/actions_test.go`, `internal/httpapi/actions_test.go` |
| R2, R10, R14, R15 / CA3, CA11–CA13, CA21, CA22 | HTTP | `internal/httpapi/list_test.go`, `actions_test.go` |
| CA1, CA2, CA5, CA9 (ponta a ponta) | app montado, com reinício e porta ocupada | `cmd/legarr/persistence_test.go` |
| Desempenho | benchmark com 50 mil jobs e teste de que a consulta usa o índice | `internal/sqlite/store_test.go` |
| R16–R22 / CA23–CA30 | Testing Library com `fetch` falso e relógio falso | `web/src/**/*.test.tsx` |

O limite de 200 ms é medido no benchmark, e não em um teste, para o CI não falhar por lentidão da máquina.

## Riscos e mitigação
- **Cancelamento no instante da gravação.** Entre a última checagem e o hard link há uma janela de microssegundos em que um job já aceito para cancelamento (`202`) termina `done`. O estado final sempre corresponde ao que está no disco.
- **Proxy reverso que troca o `Host`.** Em HTTP puro, o navegador não envia `Sec-Fetch-Site`, e a checagem compara `Origin` com `Host`. Um proxy que não preserve o `Host` causaria `403` na UI. O README vai documentar.
- **Trava exclusiva.** Não dá para consultar o banco com o legarr rodando. O backup é parar o container e copiar o arquivo.
- **Refatoração do `Service`.** Os testes da 0001 e da 0002 continuam com as mesmas asserções; só mudam as chamadas.

## Rollback
Voltar para a 0.1.0 funciona: ela ignora o `legarr.db`, e a fila volta a ser em memória. Depois de uma migração futura, uma versão anterior que já use o banco se recusa a subir (R8); aí é preciso restaurar o backup. O PR da UI pode ser revertido sozinho.

## Decisões que viram ADR
- → ADR 0008: `modernc.org/sqlite`, migrações próprias por `user_version`, journal `DELETE` e trava exclusiva.

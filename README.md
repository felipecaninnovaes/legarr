# legarr

Legendas **pt-BR** para a sua biblioteca do **Sonarr** e do **Radarr**, mesmo quando ninguém publicou uma.

Muitos lançamentos, principalmente de anime, não têm legenda em português, e ferramentas como o [Bazarr](https://github.com/morpheus65535/bazarr) não encontram nada para baixar. O legarr verifica se o vídeo já tem legenda pt-BR. Se não tiver, ele **traduz uma legenda que o arquivo já tem** (por exemplo, a faixa em inglês embutida no MKV) com um provedor de tradução plugável, que pode ser um LLM local via Ollama ou qualquer API compatível com OpenAI. A interface web segue o visual das *arr.

> **Status:** em desenvolvimento inicial. Já existem o núcleo de tradução por arquivo, disparado pela API HTTP ou pelo webhook do Sonarr/Radarr, a fila e o histórico persistentes, a imagem Docker e a UI com login, Atividade e Segurança.

> **Segurança:** o legarr pede login. Crie a conta logo após a primeira subida e **antes** de expor o legarr à internet: até lá, qualquer pessoa na rede local pode criá-la. Veja [Conta e acesso](#conta-e-acesso).

## Instalação com Docker

A imagem `ghcr.io/felipecaninnovaes/legarr` (`linux/amd64` e `linux/arm64`) já traz o `ffmpeg` e segue o modelo das imagens das *arr: configuração em `/config`, `PUID`/`PGID` e `TZ`.

```bash
curl -O https://raw.githubusercontent.com/felipecaninnovaes/legarr/main/docker-compose.example.yml
mv docker-compose.example.yml docker-compose.yml   # troque /caminho/da/midia
docker compose up -d                               # http://localhost:6868
```

Abra `http://<IP do servidor>:6868` e crie o usuário e a senha. Na primeira subida, o legarr cria `./config/config.yaml` e sobe "não configurado" até você informar o provedor de tradução (veja [Configuração](#configuração)). Depois de editar o arquivo, rode `docker compose restart legarr`.

- **`PUID`/`PGID`** (padrão `1000`): o usuário que roda o legarr e é dono das legendas e do `/config`. Use os mesmos do Sonarr/Radarr, para que eles e o player leiam e removam as legendas sem erro de permissão. O container sobe como root só para ajustar esse usuário e o dono do `/config`; a mídia nunca tem o dono alterado. `PUID=0` funciona, mas roda o legarr como root: evite. Valor que não seja um inteiro não negativo impede a subida.
- **Mídia no mesmo caminho das *arr.** Monte a biblioteca no mesmo caminho que o Sonarr/Radarr usam (no exemplo, `/data`) e aponte `LEGARR_MEDIA_ROOTS` para ele. Assim o caminho que chega pelo webhook já vale no legarr, sem `path_mappings`. Se os caminhos forem diferentes, use `path_mappings` na instância.
- **`TZ`:** o fuso dos logs, ex.: `America/Sao_Paulo`.
- **Tags:** `latest` e `X.Y.Z`/`X.Y` são releases; `edge` acompanha a `main` e `sha-<commit>` fixa um build.
- **Saúde:** a imagem tem `HEALTHCHECK` (`legarr healthcheck`, que consulta `GET /api/health`), visível em `docker ps`.
- **Proveniência:** `gh attestation verify oci://ghcr.io/felipecaninnovaes/legarr:latest --owner felipecaninnovaes`.

**Já usa o Sonarr ou o Radarr?** Se você tem um agente de IA com acesso ao servidor, cole nele o [prompt de instalação](docs/install-prompt.md). Ele levanta a sua configuração, propõe um plano e espera o seu "ok" antes de mudar algo.

Para construir e testar a imagem localmente: `just docker-smoke`.

## Rodando localmente

Requer [devbox](https://www.jetify.com/devbox) (Go, Node, pnpm e as demais ferramentas são fixadas em `devbox.json`).

```bash
devbox shell        # ou: direnv allow
just setup          # dependências e git hooks
just build          # gera bin/legarr com a UI embutida
./bin/legarr        # http://localhost:6868
```

Desenvolvimento com hot reload:

```bash
go run ./cmd/legarr     # API na porta 6868
pnpm -C web dev         # UI no Vite, com proxy de /api para a 6868
```

Requer `ffmpeg`/`ffprobe` no `PATH` (o `devbox shell` já inclui).

## Configuração

Na primeira subida, o legarr cria `$LEGARR_CONFIG_DIR/config.yaml` (padrão `/config`) com os valores padrão comentados e permissão `0600`. Enquanto faltarem `translator.base_url`, `translator.model` ou `media_roots`, ele sobe em modo "não configurado", e `/api/translations` responde `503` com a lista do que falta. Edite o arquivo e reinicie. Toda chave, exceto `instances`, tem uma variável de ambiente equivalente, que tem precedência sobre o arquivo: veja [.env.example](.env.example) e o [ADR 0004](docs/adr/0004-config-file-yaml.md). As instâncias do Sonarr e do Radarr só existem no arquivo ([ADR 0005](docs/adr/0005-arr-instances-in-config-file.md)).

## Conta e acesso

No primeiro acesso, a UI pede um usuário e uma senha (de 8 a 128 caracteres). Existe uma única conta. O legarr só aceita criá-la a partir da rede local: um IP privado, de loopback ou link-local. O Tailscale (`100.64.0.0/10`) não conta; use o IP da rede local nessa hora.

> **Docker:** em algumas instalações (Docker rootless, ou acesso por IPv6 a um container que só tem IPv4), uma conexão de fora chega com o IP do gateway do Docker e parece local. Não conte só com essa checagem: crie a conta com a porta ainda fechada para a internet.

- **Sessão:** dura 30 dias sem uso. **Sair**, no menu, encerra a atual.
- **Configurações → Segurança:** troca o usuário e a senha, mostra e renova a API key e encerra todas as sessões.
- **Senha errada:** após 5 erros em 1 minuto, o IP espera até a janela passar. Em IPv6, conta o bloco `/64` inteiro. Atrás de um proxy, configure [`LEGARR_TRUSTED_PROXIES`](#proxies-confiáveis).
- **HTTP puro:** a senha, o cookie e a API key passam em texto claro na rede. Fora da rede local, use HTTPS em um proxy reverso.
- **Um só endereço:** se você entrar por `https://` e depois por `http://` no mesmo nome, o navegador recusa o cookie novo. Além disso, os cookies não separam portas: outros serviços no mesmo IP também recebem o do legarr, como já acontece entre as *arr.

### Esqueci a senha

```bash
docker exec legarr legarr reset-auth && docker restart legarr
```

**Se o legarr estiver exposto à internet, feche o acesso externo antes** e só reabra depois de criar a conta nova, porque o reset reabre o primeiro acesso.

Fora do Docker, rode `legarr reset-auth` com o mesmo `LEGARR_CONFIG_DIR` e reinicie o legarr. Na subida seguinte, a conta e as sessões são apagadas e a UI volta ao primeiro acesso. A fila, o histórico e a API key continuam.

### Atrás de um proxy reverso

Crie a conta pela rede local antes de publicar o endereço. O proxy precisa enviar:

| Cabeçalho | Para quê |
|---|---|
| `Host` original | conferir a origem das chamadas; o nome público precisa estar em `LEGARR_ALLOWED_HOSTS` |
| `X-Forwarded-Proto` | marcar o cookie como `Secure` em HTTPS |
| `X-Forwarded-For` | recusar a criação da conta por quem vem da internet e, com `LEGARR_TRUSTED_PROXIES`, saber o IP de cada cliente |
| `X-Api-Key` | repassado sem mudança, se algum script usar o domínio |

Exemplo com nginx, com `LEGARR_ALLOWED_HOSTS=legarr.exemplo.com` no legarr:

```nginx
server {
    listen 443 ssl;
    server_name legarr.exemplo.com;
    # ssl_certificate e ssl_certificate_key

    location / {
        proxy_pass http://legarr:6868;
        proxy_set_header Host $host;
        proxy_set_header X-Forwarded-Proto $scheme;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
    }
}
```

O Caddy e o Traefik já enviam esses cabeçalhos. O legarr precisa ficar na raiz de um domínio, e não em um subcaminho.

### Proxies confiáveis

Atrás de um proxy, toda conexão chega com o IP dele. Sem configuração, quem erra a senha de fora bloqueia novos logins de todos que passam pelo proxy, e o log só mostra o IP do proxy. Para o legarr usar o IP de cada cliente, diga qual é o seu proxy:

```bash
LEGARR_TRUSTED_PROXIES=172.30.0.2
```

Aceita IPs e blocos CIDR, IPv4 e IPv6, separados por vírgula ou espaço. Nomes não valem. Com um item inválido, ou um bloco `/0`, o legarr não sobe. O IP do cliente vem só do `X-Forwarded-For`, e só quando a conexão chega de um desses endereços.

**Declare apenas o seu proxy.** Quem conecta de um endereço confiável pode inventar o próprio IP e escapar do limite de senhas. Evite blocos amplos, como `172.16.0.0/12` ou a rede de casa inteira.

**No Docker**, o mais seguro é um IP fixo para o proxy, em uma rede só dele e do legarr:

```yaml
services:
  proxy:
    networks:
      proxy:
        ipv4_address: 172.30.0.2
  legarr:
    environment:
      LEGARR_TRUSTED_PROXIES: 172.30.0.2
    networks: [proxy]
networks:
  proxy:
    ipam:
      config:
        - subnet: 172.30.0.0/24
          ip_range: 172.30.0.128/25 # os IPs automáticos saem daqui, e o do proxy fica livre
```

Para ver os IPs e a sub-rede de uma rede que já existe:

```bash
docker network inspect <rede> --format '{{range .IPAM.Config}}{{.Subnet}} gateway {{.Gateway}}{{"\n"}}{{end}}{{range .Containers}}{{.Name}} {{.IPv4Address}}{{"\n"}}{{end}}'
```

- **Sub-rede inteira:** ela inclui o gateway do Docker. Use-a só se a porta do legarr não estiver publicada (sem `ports:`), para que apenas o proxy o alcance.
- **Gateway:** dependendo da instalação, conexões de fora chegam com o IP dele, e confiar nele é confiar em todas. Se o proxy roda no próprio host, e não em um container, é esse IP que o legarr vê. Nesse caso, publique a porta só para o host (`127.0.0.1:6868:6868`) antes de declará-lo.
- **Proxies em cadeia:** declare todos. Com uma CDN na frente, inclua os blocos dela ou configure o seu proxy para repassar o IP real no `X-Forwarded-For`.
- **Primeiro acesso:** um proxy confiável que não envia `X-Forwarded-For` recebe `403` ao criar a conta.

Para conferir, erre a senha uma vez pelo proxy e veja o log: `login failed ip=` precisa mostrar o IP do seu aparelho. Se o legarr receber um `X-Forwarded-For` de um endereço que não está na lista, avisa uma vez no log, com o IP. Qualquer um pode enviar esse cabeçalho, então só inclua o IP se for mesmo o do seu proxy.

### fail2ban

Cada falha de login gera uma linha estável no log:

```
2026/12/28 10:00:00 WARN login failed ip=192.168.0.20 reason=bad_credentials
```

`reason` é `bad_credentials` ou `rate_limited`. O usuário e a senha digitados nunca aparecem. Filtro:

```ini
[Definition]
failregex = WARN login failed ip=<HOST> reason=
```

**Atrás de um proxy**, configure antes [`LEGARR_TRUSTED_PROXIES`](#proxies-confiáveis) e confira que `ip=` mostra o cliente. Sem isso, o IP é o do proxy, e o fail2ban o baniria.

O bloqueio no firewall só funciona se as conexões do cliente chegam direto à máquina do fail2ban: com uma CDN ou um túnel na frente, elas chegam com outro IP. Se o proxy roda em container, o bloqueio precisa ir para a cadeia `DOCKER-USER` do iptables, porque as portas publicadas não passam pela `INPUT`.

## Interface web

Abra `http://localhost:6868`. A seção **Atividade** tem duas telas, que se atualizam sozinhas a cada 5 segundos enquanto a aba está visível:

- **Fila:** o job em andamento, com o progresso em falas, e os próximos. **Traduzir vídeo** recebe um caminho absoluto, e **Cancelar** tira um job da fila ou interrompe o que está em andamento.
- **Histórico:** o resultado de cada job e o motivo quando ele falhou ou foi pulado. Dá para **Tentar novamente**, **Remover** um item e **Limpar histórico**. Nenhuma dessas ações apaga vídeos ou legendas.

Se faltar configuração, a tela lista as chaves a preencher no `config.yaml`. O mesmo está disponível pela API, abaixo.

O legarr não abre dentro de um iframe (por exemplo, em painéis como o Organizr), para que outro site não induza cliques nos botões. Use um link comum.

## Traduzindo um vídeo pela API

A API exige a API key, que está em **Configurações → Segurança**, no cabeçalho `X-Api-Key`. Ela só dá acesso a `/api/translations`, e nunca vai na URL.

```bash
export LEGARR_API_KEY=<API key>
curl -s -X POST localhost:6868/api/translations \
  -H "X-Api-Key: $LEGARR_API_KEY" \
  -H 'Content-Type: application/json' \
  -d '{"path": "/tv/Show/Season 01/Show S01E01.mkv"}'
# → 202 {"id": "3f9c…", "status": "queued", ...}

curl -s -H "X-Api-Key: $LEGARR_API_KEY" localhost:6868/api/translations/3f9c…
# → {"status": "done", "output": "/tv/Show/Season 01/Show S01E01.pt-BR.srt", "source": {"language": "eng", "kind": "embedded", "track": 2}, ...}
```

O caminho precisa estar dentro de `media_roots`. Os jobs terminam como `done`, `skipped` (por exemplo, `already_has_portuguese`, `no_source` ou `output_exists`), `failed` (por exemplo, `invalid_path` ou `interrupted`) ou `canceled`, e o campo `reason` traz o motivo quando há um. O legarr nunca altera o vídeo nem legendas existentes: ele só cria `<vídeo>.pt-BR.srt|ass`.

### Fila e histórico

Todas as chamadas exigem a API key. Sem ela, a resposta é `401`.

| Chamada | Faz |
|---|---|
| `GET /api/translations?state=active` | o job em andamento e a fila, em ordem de execução |
| `GET /api/translations?state=finished&page=1&page_size=50` | o histórico, do mais recente ao mais antigo (`page_size` até 200) |
| `POST /api/translations/{id}/cancel` | cancela um job da fila (`200`) ou em andamento (`202`) |
| `POST /api/translations/{id}/retry` | cria um job novo a partir de um `failed`, `skipped` ou `canceled` |
| `DELETE /api/translations/{id}` | remove um job terminado do histórico |
| `DELETE /api/translations` | limpa o histórico |

Apagar jobs nunca apaga vídeos nem legendas. As chamadas que alteram dados respondem `403` a navegadores vindos de outra origem; `curl` e scripts funcionam normalmente. Com um proxy reverso, preserve o cabeçalho `Host` original, porque em HTTP puro a origem é comparada com ele.

**Acesso por um domínio próprio:** defina `LEGARR_ALLOWED_HOSTS=legarr.exemplo.com` (separe vários por vírgula). Sem isso, a UI e a API respondem `403` a nomes públicos, para que um site malicioso não alcance o legarr apontando o próprio DNS para a sua rede. IPs, `localhost`, nomes sem ponto (como `legarr`) e nomes locais (`.local`, `.lan`, `.home`, `.internal`, `.localdomain`, `.home.arpa`) já funcionam. O webhook não é afetado, pois tem token.

### Banco de dados e backup

Os jobs ficam em `$LEGARR_CONFIG_DIR/legarr.db` (SQLite) e sobrevivem a reinícios. O job em andamento recomeça do início; se o legarr cair três vezes durante o mesmo job, ele termina como `failed` (`interrupted`). O histórico fica guardado até você limpá-lo.

- **`/config` precisa ficar em disco local.** As travas do SQLite não são confiáveis em NFS e SMB. A mídia pode ficar na rede.
- **Um só legarr por `/config`.** Um segundo processo no mesmo banco não sobe.
- **Backup:** pare o legarr e copie o `/config`. Com ele rodando, a cópia do banco pode sair inconsistente. Guarde a cópia em local seguro: ela traz a API key e as chaves do `config.yaml`. A senha está lá só como hash.
- **Voltar a uma versão anterior:** uma atualização pode mudar o banco, e a versão antiga então não sobe. Faça um backup antes de atualizar.
- **Banco danificado ou de uma versão mais nova:** o legarr não sobe, e o log cita o arquivo e a causa. Ele nunca apaga nem recria o banco: restaure um backup ou mova o arquivo para começar sem histórico.

### Teste manual com Ollama

Os testes automáticos nunca chamam um LLM real. Para testar de ponta a ponta:

```bash
ollama pull qwen3:8b            # ou outro modelo
export LEGARR_CONFIG_DIR=$PWD/.legarr LEGARR_MEDIA_ROOTS=$HOME/Videos
export LEGARR_TRANSLATOR_BASE_URL=http://localhost:11434/v1 LEGARR_TRANSLATOR_MODEL=qwen3:8b
go run ./cmd/legarr
# em outro terminal: o POST acima com um vídeo em ~/Videos que tenha legenda em inglês
```

## Webhook do Sonarr e do Radarr

Com o webhook configurado, cada arquivo que o Sonarr ou o Radarr importar ou atualizar entra na fila de tradução sozinho. Quando a legenda é gravada, o legarr pede um rescan à *arr, que passa a mostrar a `.pt-BR`.

1. No `config.yaml`, declare a instância. Gere o token com `openssl rand -hex 32`:
   ```yaml
   instances:
     - name: sonarr
       type: sonarr                 # ou radarr
       url: http://sonarr:8989
       api_key: "<Settings → General → API Key>"
       webhook_token: "<token gerado>"
       path_mappings:               # só se a *arr vê os arquivos em outro caminho
         - from: /data/tv           # caminho na *arr
           to: /tv                  # o mesmo diretório no legarr (dentro de media_roots)
   ```
2. Na *arr, crie **Settings → Connect → + → Webhook**:
   - **URL:** `http://legarr:6868/api/webhooks/sonarr` (o `name` da instância);
   - **Method:** `POST`; **Username:** qualquer valor; **Password:** o `webhook_token`;
   - **Triggers:** *On File Import* (no Radarr, *On Import*) e *On File Upgrade* (no Radarr, *On Upgrade*). Os demais eventos são aceitos e ignorados, inclusive *On Import Complete*.
3. Reinicie o legarr e clique em **Test** na *arr. A resposta deve ser `200`.

Sem `webhook_token`, toda chamada responde `401`. O token precisa ter pelo menos 32 caracteres. O token vai em Basic auth: use HTTPS (um proxy reverso) se a *arr e o legarr não estiverem na mesma rede confiável. O resultado do rescan aparece em `GET /api/translations/{id}`, em `rescan.status` (`pending`, `ok` ou `failed` com `reason`, por exemplo `request_failed: timeout` ou `http_status: 401 Unauthorized`; o erro completo fica no log). O legarr não segue redirects da *arr: aponte a `url` direto para ela, e não para uma página de login. O rescan roda depois da tradução, no mesmo worker, e espera até 30 s. Uma *arr fora do ar atrasa a fila, mas não marca o job como falho.

### Teste manual com uma *arr real

Os testes automáticos usam uma *arr falsa. Para conferir com uma real:

1. Suba o legarr configurado (veja o teste com Ollama acima) com a instância no `config.yaml`. A `url` precisa ser alcançável a partir do legarr.
2. Na *arr, crie o webhook como acima e clique em **Test**. Deve aparecer `200`, e nenhum job é criado.
3. Importe um episódio ou filme com legenda em inglês (ou use **Manual Import**). O log do legarr mostra `translation queued` e depois `rescan requested`.
4. Na *arr, abra o episódio ou filme: a legenda `pt-BR` aparece em *Files*/*Extras*.
5. Para conferir o upgrade, rode **Search** com um perfil que aceite uma qualidade melhor. A `.pt-BR` antiga vai para a lixeira da *arr, e o arquivo novo é traduzido.

## Contribuindo

| Comando | Faz |
|---|---|
| `just check` | fmt-check + lint + testes (o mesmo que o CI roda) |
| `just test <alvo>` | um pacote Go (`internal/httpapi`), um teste (`./internal/httpapi -run TestHealth`) ou um arquivo web (`web/src/App.test.tsx`) |
| `just fmt` | formata Go (gofmt) e web (biome) |

- Branches curtas a partir de `main` (`feat/`, `fix/`, …), PR com rebase merge (histórico linear, sem squash) e [Conventional Commits](https://www.conventionalcommits.org/pt-br/).
- Toda mudança de comportamento vem com teste.
- Arquitetura: [docs/architecture.md](docs/architecture.md) · Decisões: [docs/adr/](docs/adr/) · Segurança: [SECURITY.md](SECURITY.md).

## Desenvolvimento com IA

Este repositório foi criado a partir de um modelo para desenvolvimento com **Claude Code**: contexto em [CLAUDE.md](CLAUDE.md), fluxo spec-driven (`/spec` → `/plan` → `/implement` → `/review` → `/ship`), hooks que bloqueiam segredos e commits na `main` e um contrato único de comandos via `just`. Detalhes em [docs/workflow.md](docs/workflow.md); os princípios estão em [docs/ai-guidelines.md](docs/ai-guidelines.md).

## Licença
[MIT](LICENSE) © Felipe Canin Novaes

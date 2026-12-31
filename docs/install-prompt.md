<!-- Prompt para colar em um agente de IA com acesso ao servidor. Como usar: README, seção "Instalação com Docker". Ao mudar a instalação, a configuração ou o webhook, atualize também este arquivo. -->

# Tarefa: integrar o legarr à minha instalação existente do Sonarr/Radarr

O legarr é um serviço self-hosted que gera legendas pt-BR. Quando o Sonarr ou o Radarr importa um vídeo sem legenda em português, ele traduz uma legenda que já existe (embutida ou externa) com uma API compatível com OpenAI, grava `<vídeo>.pt-BR.srt|ass` e pede um rescan à *arr. Ele não baixa legendas (isso é do Bazarr, e os dois podem conviver) e não altera vídeos nem legendas existentes.

Documentação: https://github.com/felipecaninnovaes/legarr (README e `docker-compose.example.yml`). Se algo aqui divergir do README, me avise antes de seguir.

## Regras
- Só Sonarr e Radarr são suportados. Lidarr, Readarr, Prowlarr e outros ficam de fora.
- Comece só lendo. Mostre o que encontrou e o plano, e espere meu "ok" antes de alterar algo.
- Faça backup de cada arquivo que for editar. Não recrie nem reinicie os containers das *arr sem me perguntar.
- Nunca mostre API keys, tokens ou senhas na conversa ou em logs, nem os grave em arquivo versionado. Ao inspecionar containers, filtre variáveis sensíveis.
- Não exponha o legarr à internet nesta tarefa.

## 1. Levantamento (somente leitura)
Descubra, e pergunte só o que não conseguir descobrir:
- como as *arr rodam (Compose, `docker run`, Unraid, Synology, nativo) e onde está a configuração;
- nome, porta e quantidade de instâncias do Sonarr e do Radarr, e se usam URL base (ex.: `/sonarr`);
- `PUID`, `PGID` e `TZ` delas;
- a rede Docker em que estão;
- os volumes de mídia: caminho no host → caminho no container, e as Root Folders de cada *arr;
- se a porta 6868 está livre e se o `/config` ficará em disco local (NFS e SMB não servem, por causa do SQLite);
- se já existe um legarr instalado e em qual versão. Se for a 0.1.0, siga antes as notas de atualização da v0.2.0: https://github.com/felipecaninnovaes/legarr/releases/tag/v0.2.0;
- qual provedor de tradução vou usar: Ollama (URL e modelo) ou API externa (URL, modelo e chave). Avise que uma API externa recebe o texto das legendas e pode ter custo.

## 2. Serviço
Adapte à minha instalação:

```yaml
services:
  legarr:
    image: ghcr.io/felipecaninnovaes/legarr:0.2
    container_name: legarr
    environment:
      - PUID=1000                  # os mesmos das *arr
      - PGID=1000
      - TZ=America/Sao_Paulo
      - LEGARR_MEDIA_ROOTS=/data   # caminhos DENTRO do container, separados por vírgula
      - LEGARR_TRANSLATOR_BASE_URL=http://ollama:11434/v1
      - LEGARR_TRANSLATOR_MODEL=<modelo>
      # - LEGARR_TRANSLATOR_API_KEY=${LEGARR_TRANSLATOR_API_KEY}   # no .env; vazio para Ollama
    volumes:
      - ./legarr/config:/config
      - /caminho/no/host:/data     # o MESMO caminho interno que as *arr usam
    ports:
      - 6868:6868
    networks: [<rede das *arr>]
    restart: unless-stopped
```

- **Mídia:** monte com escrita (sem `:ro`) e com o mesmo caminho interno das *arr. Se o Sonarr vê `/tv` e o Radarr vê `/movies`, monte os dois e use `LEGARR_MEDIA_ROOTS=/tv,/movies`. Só use `path_mappings` se não der para igualar.
- **Rede:** se o serviço ficar em outro projeto Compose, declare a rede das *arr como `external: true`. `legarr`, `sonarr` e `radarr` precisam se resolver pelo nome.
- **Ollama no host:** dentro do container, `localhost` é o próprio container. Use `http://host.docker.internal:11434/v1` com `extra_hosts: ["host.docker.internal:host-gateway"]`, e confira se o Ollama escuta fora de `127.0.0.1`.
- **Versão:** use a 0.2.0 ou mais nova; a 0.1.0 não tem login. A tag `0.2` recebe só correções, e `latest` acompanha toda release. Antes de atualizar, pare o legarr e copie o `/config`.

Suba só o legarr e confira: `docker ps` mostra `healthy` e `GET /api/health` responde.

## 3. Conta
Peça que eu abra `http://<IP do servidor>:6868` pela rede local e crie o usuário e a senha **agora**. Até lá, qualquer pessoa na rede pode criar a conta. A senha é minha: não a peça.

## 4. Instâncias
Na primeira subida, o legarr cria `config.yaml` em `/config`, com permissão `0600`. As instâncias só existem nesse arquivo, não em variáveis. Gere um token por instância com `openssl rand -hex 32` e substitua o `instances: []`:

```yaml
instances:
  - name: sonarr                 # minúsculas, dígitos e hífens; único
    type: sonarr                 # sonarr ou radarr
    url: http://sonarr:8989      # direto na *arr, sem página de login no caminho; inclua a URL base, se houver
    api_key: "<Settings → General → API Key>"
    webhook_token: "<token de pelo menos 32 caracteres>"
    # path_mappings:             # só se os caminhos forem diferentes
    #   - from: /data/tv         # como a *arr vê
    #     to: /tv                # como o legarr vê, dentro de LEGARR_MEDIA_ROOTS
  - name: radarr
    type: radarr
    url: http://radarr:7878
    api_key: "<API key do Radarr>"
    webhook_token: "<outro token>"
```

Se você não tiver acesso às chaves, deixe marcadores e diga onde devo preenchê-los. Depois, reinicie só o legarr e veja o log: um erro no arquivo impede a subida e cita a linha.

## 5. Webhook em cada *arr
Oriente-me a criar em **Settings → Connect → + → Webhook** (ou crie pela API da *arr, se eu autorizar):
- **URL:** `http://legarr:6868/api/webhooks/<name da instância>`
- **Method:** `POST`
- **Username:** qualquer valor
- **Password:** o `webhook_token` da instância
- **Triggers:** no Sonarr, *On File Import* e *On File Upgrade*; no Radarr, *On Import* e *On Upgrade*

Clique em **Test**: a resposta deve ser `200`, sem criar job.

## 6. Teste de ponta a ponta
1. Escolha comigo um vídeo curto, com legenda de texto em inglês, espanhol ou japonês e sem legenda em português.
2. Na UI, em **Atividade → Fila → Traduzir vídeo**, informe o caminho como o legarr o vê.
3. Espere `done`. Confira que o `.pt-BR.srt|ass` está ao lado do vídeo, com o dono certo (`PUID:PGID`).
4. Importe um episódio ou filme pela *arr. O log do legarr deve mostrar `translation queued` e depois `rescan requested`, e a legenda deve aparecer na *arr.

O webhook só vale para importações novas. Vídeos que já estão na biblioteca precisam ser enviados um a um, pela UI ou por `POST /api/translations`. Não envie a biblioteca inteira sem me perguntar.

## Diagnóstico
| Sintoma | Causa provável |
|---|---|
| "não configurado" ou `503` | falta `media_roots`, `base_url` ou `model` |
| `401` no Test | token diferente, ou `webhook_token` vazio |
| A *arr não conecta | redes Docker diferentes ou nome errado |
| `failed: invalid_path` | caminho fora de `LEGARR_MEDIA_ROOTS`, volume diferente ou falta de `path_mappings` |
| `skipped: no_source` | o vídeo não tem uma legenda que sirva de origem |
| `skipped: already_has_portuguese` | o vídeo já tem legenda em português |
| Erro ao gravar a legenda | `PUID`/`PGID` errados ou mídia montada como `:ro` |
| Legenda criada, mas a *arr não mostra | `url` ou `api_key` da instância; veja `rescan.status` do job |
| `403` por domínio próprio | falta `LEGARR_ALLOWED_HOSTS` |

## Entrega
No fim, resuma: arquivos alterados e onde estão os backups, resultado de cada verificação, o que ficou pendente para mim e como desfazer (remover os webhooks, parar o serviço e restaurar os backups; as legendas geradas permanecem).

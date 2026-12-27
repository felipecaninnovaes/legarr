---
paths:
  - "**/*.go"
---
- Hexagonal: o núcleo de domínio não importa `internal/httpapi` nem adapters; adapters implementam interfaces (portas) declaradas por quem as consome.
- `context.Context` é o primeiro parâmetro de toda função que faz I/O ou chama processo externo.
- Erros: embrulhe com `fmt.Errorf("...: %w", err)`; compare com `errors.Is/As`. Sem `panic` fora de `main` e de invariantes impossíveis.
- Processos externos (`ffmpeg`, `ffprobe`): `exec.CommandContext` com argumentos separados, nunca via `sh -c` com caminho de arquivo interpolado.
- Testes: tabela + `t.Run`; HTTP com `httptest`; dependências externas atrás de interfaces falsificáveis, sem rede nos testes.

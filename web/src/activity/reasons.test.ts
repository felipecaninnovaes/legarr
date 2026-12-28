import { describeReason, describeRescan, languageName } from "./reasons";

describe("describeReason", () => {
  // Every Reason* code of internal/translation/runner.go.
  it.each([
    ["already_has_portuguese", "O vídeo já tem legenda em português"],
    ["no_source", "Nenhuma legenda de origem que dê para traduzir"],
    ["empty_source", "A legenda de origem está vazia"],
    ["output_exists", "O arquivo da legenda pt-BR já existe"],
    ["probe_error", "Não foi possível analisar o vídeo"],
    ["extract_error", "Não foi possível extrair a legenda do vídeo"],
    ["read_error", "Não foi possível ler a legenda de origem"],
    ["parse_error", "A legenda de origem tem formato inválido"],
    ["translation_failed", "O provedor de tradução falhou"],
    ["write_error", "Não foi possível gravar a legenda"],
    ["invalid_path", "O caminho do vídeo não é mais válido"],
    ["interrupted", "Interrompido por três quedas do legarr"],
  ])("CA25: %s", (code, text) => {
    expect(describeReason(code)).toEqual({ text });
    expect(describeReason(`${code}: batch 1: HTTP 500`)).toEqual({
      text,
      detail: "batch 1: HTTP 500",
    });
  });

  it("CA25: shows an unknown code itself", () => {
    expect(describeReason("brand_new")).toEqual({ text: "brand_new" });
    expect(describeReason("brand_new: why")).toEqual({
      text: "brand_new",
      detail: "why",
    });
    expect(describeReason("constructor")).toEqual({ text: "constructor" });
  });

  it("translates the details of invalid_path", () => {
    expect(describeReason("invalid_path: file not found").detail).toBe(
      "arquivo não encontrado",
    );
  });
});

it.each([
  [undefined, "", undefined],
  [{ status: "ok" }, "Pedido", undefined],
  [{ status: "pending" }, "Pendente", undefined],
  [
    { status: "failed", reason: "missing_id" },
    "Falhou",
    "o webhook não trouxe o ID",
  ],
  [
    { status: "failed", reason: "http_status: 401 Unauthorized" },
    "Falhou",
    "a *arr respondeu 401 Unauthorized",
  ],
  [
    { status: "failed", reason: "request_failed: timeout" },
    "Falhou",
    "sem resposta da *arr (timeout)",
  ],
  [
    { status: "failed", reason: 'request_failed: unknown instance "tv"' },
    "Falhou",
    "a instância não está mais no config.yaml",
  ],
  [
    { status: "failed", reason: "request_failed: no instance is configured" },
    "Falhou",
    "a instância não está mais no config.yaml",
  ],
  [{ status: "failed", reason: "brand_new" }, "Falhou", "brand_new"],
] as const)("describeRescan(%j)", (rescan, text, detail) => {
  expect(describeRescan(rescan)).toEqual({ text, detail });
});

it.each([
  ["en", "inglês"],
  ["eng", "inglês"],
  ["jpn", "japonês"],
  ["", "desconhecido"],
  ["not a tag", "not a tag"],
])("languageName(%j)", (tag, name) => {
  expect(languageName(tag)).toBe(name);
});

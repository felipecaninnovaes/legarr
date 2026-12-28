import type { Job } from "../api";
import { translateMessage } from "../messages";

export type Description = { text: string; detail?: string };

/** The Reason codes of internal/translation. */
const reasons = new Map([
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
]);

/** Splits "code: detail"; the detail is optional. */
function split(reason: string): [code: string, detail?: string] {
  const i = reason.indexOf(": ");
  return i < 0 ? [reason] : [reason.slice(0, i), reason.slice(i + 2)];
}

export function describeReason(reason: string): Description {
  const [code, detail] = split(reason);
  return {
    text: reasons.get(code) ?? code,
    detail: detail && translateMessage(detail),
  };
}

export function describeRescan(rescan: Job["rescan"]): Description {
  switch (rescan?.status) {
    case undefined:
      return { text: "" };
    case "ok":
      return { text: "Pedido" };
    case "pending":
      return { text: "Pendente" };
    default:
      return { text: "Falhou", detail: rescanReason(rescan?.reason ?? "") };
  }
}

function rescanReason(reason: string): string {
  const [code, detail] = split(reason);
  switch (code) {
    case "missing_id":
      return "o webhook não trouxe o ID";
    case "http_status":
      return `a *arr respondeu ${detail}`;
    case "request_failed":
      if (
        detail?.startsWith("unknown instance") ||
        detail === "no instance is configured"
      ) {
        return "a instância não está mais no config.yaml";
      }
      return `sem resposta da *arr (${detail})`;
    default:
      return reason;
  }
}

const languages = new Intl.DisplayNames("pt-BR", { type: "language" });

/** The pt-BR name of a language tag such as "en" or "eng". */
export function languageName(tag: string): string {
  if (!tag) return "desconhecido";
  try {
    return languages.of(tag) ?? tag;
  } catch {
    return tag; // not a valid tag; it comes from the video file
  }
}

import { ApiError } from "./api";

// Texts the API answers in English, by their exact start.
const texts: [start: string, text: string][] = [
  ["wrong username or password", "Usuário ou senha incorretos."],
  ["wrong current password", "A senha atual está incorreta."],
  ["login required", "Sua sessão terminou. Entre de novo."],
  [
    "too many wrong passwords",
    "Muitas senhas erradas. Espere um minuto e tente de novo.",
  ],
  ["an account already exists", "A conta já foi criada."],
  [
    "the account can only be created from the local network",
    "A conta só pode ser criada a partir da rede local. Abra o legarr pelo IP do servidor, por exemplo http://192.168.0.10:6868, em um aparelho da mesma rede.",
  ],
  [
    "invalid account: username",
    "O usuário precisa ter de 1 a 64 caracteres, sem espaços nas pontas.",
  ],
  ["invalid account: password", "A senha precisa ter de 8 a 128 caracteres."],
  ["invalid account: nothing to change", "Não há nada para mudar."],
  ["file not found", "arquivo não encontrado"],
  ["path is outside the media roots", "o caminho está fora de media_roots"],
  ["path must be absolute", "o caminho precisa ser absoluto"],
  ["path must not contain", 'o caminho não pode conter ".."'],
  ["path must be valid UTF-8", "o caminho precisa ser UTF-8 válido"],
  ["path now leads to another file", "o caminho agora leva a outro arquivo"],
  ["path is required", "informe o caminho do vídeo"],
  ["not a regular file", "não é um arquivo comum"],
  ["not a video file", "não é um arquivo de vídeo"],
  ["translation has already finished", "A tradução já terminou."],
  [
    "translation is queued or running",
    "A tradução ainda está na fila ou em andamento.",
  ],
  ["translation not found", "A tradução não existe mais."],
  [
    "only failed, skipped and canceled",
    "Só dá para repetir o que falhou, foi pulado ou foi cancelado.",
  ],
  [
    "could not",
    "O legarr não conseguiu concluir a ação. Veja o log do servidor.",
  ],
  [
    "cross-origin request rejected",
    "O legarr recusou a origem desta página. Confira o cabeçalho Host no proxy reverso.",
  ],
  [
    "legarr is not configured",
    "O legarr ainda não está configurado. Complete o config.yaml e reinicie.",
  ],
  [
    "unknown Host",
    "O legarr não reconhece este endereço. Inclua-o em LEGARR_ALLOWED_HOSTS.",
  ],
];

/** The pt-BR text of an API message; an unknown message is returned as is. */
export function translateMessage(message: string): string {
  return texts.find(([start]) => message.startsWith(start))?.[1] ?? message;
}

const INVALID_PATH = "invalid path: ";

export function errorMessage(e: unknown): string {
  if (!(e instanceof ApiError)) return "Erro inesperado na interface.";
  if (e.message.startsWith(INVALID_PATH)) {
    return `Caminho recusado: ${translateMessage(e.message.slice(INVALID_PATH.length))}.`;
  }
  if (e.retryAfter) {
    const unit = e.retryAfter === 1 ? "segundo" : "segundos";
    return `Muitas senhas erradas. Tente de novo em ${e.retryAfter} ${unit}.`;
  }
  return translateMessage(e.message);
}

import { type FormEvent, useId, useRef, useState } from "react";
import { api } from "../api";
import { Dialog, DialogButtons } from "../layout/Dialog";
import { errorMessage } from "../messages";
import styles from "./TranslateDialog.module.css";

type Props = {
  open: boolean;
  onClose: () => void;
  /** Called after the API accepted a video. */
  onAccepted: () => void;
};

export function TranslateDialog({ open, onClose, onAccepted }: Props) {
  const [path, setPath] = useState("");
  const [error, setError] = useState<string>();
  const [sending, setSending] = useState(false);
  const busy = useRef(false); // state would be late for a double click
  const id = useId();

  async function submit(e: FormEvent) {
    e.preventDefault();
    if (busy.current) return;
    busy.current = true;
    setSending(true);
    setError(undefined);
    try {
      await api.translate(path);
      setPath("");
      onClose();
      onAccepted();
    } catch (e) {
      setError(errorMessage(e));
    } finally {
      busy.current = false;
      setSending(false);
    }
  }

  return (
    <Dialog title="Traduzir vídeo" open={open} onClose={onClose}>
      <form onSubmit={submit}>
        <label htmlFor={`${id}path`}>Caminho do vídeo</label>
        <input
          id={`${id}path`}
          className={styles.input}
          type="text"
          value={path}
          onChange={(e) => setPath(e.target.value)}
          placeholder="/tv/Show/Season 01/Show S01E01.mkv"
          required
          autoComplete="off"
          spellCheck={false}
          aria-invalid={error !== undefined}
          aria-describedby={`${id}hint ${id}error`}
        />
        <p id={`${id}hint`} className={styles.hint}>
          Caminho absoluto, como o legarr o vê, dentro de{" "}
          <code>media_roots</code>.
        </p>
        <div id={`${id}error`}>
          {error && (
            <p role="alert" className={styles.error}>
              {error}
            </p>
          )}
        </div>
        <DialogButtons>
          <button type="button" onClick={onClose}>
            Fechar
          </button>
          <button type="submit" className="primary" disabled={sending}>
            {sending ? "Enviando…" : "Traduzir"}
          </button>
        </DialogButtons>
      </form>
    </Dialog>
  );
}

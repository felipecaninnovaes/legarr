import { type FormEvent, useRef, useState } from "react";
import { errorMessage } from "./messages";

/**
 * Runs a form's action once per submit, keeping the error to show. The
 * action returns a text to refuse the form before calling the API.
 */
export function useSubmit(action: () => Promise<string | undefined>) {
  const [error, setError] = useState<string>();
  const [sending, setSending] = useState(false);
  const busy = useRef(false); // state would be late for a double click

  async function submit(e: FormEvent) {
    e.preventDefault();
    if (busy.current) return;
    busy.current = true;
    setSending(true);
    setError(undefined);
    try {
      setError(await action());
    } catch (e) {
      setError(errorMessage(e));
    } finally {
      busy.current = false;
      setSending(false);
    }
  }
  return { submit, error, sending };
}

import { useCallback, useEffect, useRef, useState } from "react";

const INTERVAL = 5_000;
const STUCK = 30_000;

type State<T> = { data?: T; error?: Error };

/**
 * Loads now, every 5 s while the tab is visible and again when it becomes
 * visible. An error keeps the last data. load must be stable (useCallback);
 * a new one is loaded at once.
 */
export function usePolling<T>(load: (signal: AbortSignal) => Promise<T>) {
  const [state, setState] = useState<State<T>>({});
  const run = useRef<() => Promise<void>>(async () => {});

  useEffect(() => {
    let current: { abort: AbortController; since: number } | undefined;
    let timer: ReturnType<typeof setInterval> | undefined;

    async function start() {
      current?.abort.abort();
      const call = { abort: new AbortController(), since: Date.now() };
      current = call;
      clearInterval(timer);
      timer = setInterval(tick, INTERVAL);
      let next: (s: State<T>) => State<T>;
      try {
        const data = await load(call.abort.signal);
        next = () => ({ data });
      } catch (e) {
        next = (s) => ({ ...s, error: e as Error });
      }
      if (current !== call) return; // a newer call replaced this one
      current = undefined;
      setState(next);
    }

    function tick() {
      if (document.visibilityState === "hidden") return;
      if (current && Date.now() - current.since < STUCK) return;
      void start();
    }

    function onVisibility() {
      if (document.visibilityState !== "hidden") void start();
    }

    run.current = start;
    onVisibility();
    document.addEventListener("visibilitychange", onVisibility);
    return () => {
      document.removeEventListener("visibilitychange", onVisibility);
      clearInterval(timer);
      current?.abort.abort();
      current = undefined;
      run.current = async () => {};
    };
  }, [load]);

  /** Loads now; call it after an action. */
  const refresh = useCallback(() => run.current(), []);
  return { ...state, refresh };
}

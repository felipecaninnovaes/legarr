import { useCallback, useEffect, useState } from "react";
import { api } from "../api";
import { usePolling } from "../usePolling";

/** A page of the queue or of the history, kept up to date. */
export function useJobs(state: "active" | "finished") {
  const [page, setPage] = useState(1);
  const load = useCallback(
    (signal: AbortSignal) => api.list(state, page, signal),
    [state, page],
  );
  const { data, error, refresh } = usePolling(load);

  // Jobs may have left since the page was chosen: go back to the last one.
  useEffect(() => {
    if (data && data.page > 1 && data.items.length === 0) {
      setPage(Math.max(1, Math.ceil(data.total / data.page_size)));
    }
  }, [data]);

  return { data, error, refresh, setPage };
}

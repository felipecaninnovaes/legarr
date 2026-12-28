import type { JobPage } from "../api";
import styles from "./Pager.module.css";

/** Previous and next page; nothing when everything fits in one. */
export function Pager({
  data,
  onPage,
}: {
  data: JobPage;
  onPage: (page: number) => void;
}) {
  const last = Math.ceil(data.total / data.page_size);
  if (last <= 1) return null;
  return (
    <nav aria-label="Paginação" className={styles.pager}>
      <button
        type="button"
        disabled={data.page <= 1}
        onClick={() => onPage(data.page - 1)}
      >
        Anterior
      </button>
      <span>{`Página ${data.page} de ${last} (${data.total} no total)`}</span>
      <button
        type="button"
        disabled={data.page >= last}
        onClick={() => onPage(data.page + 1)}
      >
        Próxima
      </button>
    </nav>
  );
}

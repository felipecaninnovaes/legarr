import { useState } from "react";
import { api, type Job } from "../api";
import { Page } from "../layout/Page";
import { ConfirmDialog } from "../layout/ConfirmDialog";
import styles from "./HistoryPage.module.css";
import {
  type Column,
  DateTime,
  fileName,
  JobButton,
  JobTable,
  StatusLabel,
  Video,
} from "./JobTable";
import { Pager } from "./Pager";
import { PageState } from "./PageState";
import {
  type Description,
  describeReason,
  describeRescan,
  languageName,
} from "./reasons";
import { useAction } from "./useAction";
import { useJobs } from "./useJobs";

export function HistoryPage() {
  const { data, error, refresh, setPage } = useJobs("finished");
  const { run, busy, ...action } = useAction(refresh);
  const [confirming, setConfirming] = useState(false);

  const retry = (job: Job) =>
    run(async () => {
      await api.retry(job.id);
      return `${fileName(job)} voltou para a Fila.`;
    });
  const remove = (job: Job) =>
    run(async () => {
      await api.remove(job.id);
      return undefined;
    });
  const clear = () =>
    run(async () => {
      const { deleted } = await api.clearHistory();
      return deleted === 1
        ? "1 item removido do histórico."
        : `${deleted} itens removidos do histórico.`;
    });

  const columns: Column[] = [
    { header: "Vídeo", cell: (job) => <Video job={job} /> },
    { header: "Resultado", cell: (job) => <StatusLabel status={job.status} /> },
    {
      header: "Motivo",
      cell: (job) =>
        job.reason && (
          <div className={styles.reason}>
            <Described {...describeReason(job.reason)} />
          </div>
        ),
    },
    {
      header: "Idioma",
      cell: (job) => job.source && languageName(job.source.language),
    },
    {
      header: "Rescan",
      cell: (job) => <Described {...describeRescan(job.rescan)} />,
    },
    {
      header: "Terminado em",
      cell: (job) => job.finished_at && <DateTime value={job.finished_at} />,
    },
    {
      header: "Ações",
      cell: (job) => (
        <div className={styles.actions}>
          {job.status !== "done" && (
            <JobButton
              job={job}
              busy={busy}
              label="Tentar novamente"
              onClick={() => retry(job)}
            />
          )}
          <JobButton
            job={job}
            busy={busy}
            label="Remover"
            onClick={() => remove(job)}
          />
        </div>
      ),
    },
  ];

  return (
    <Page
      title="Histórico"
      actions={
        <button
          type="button"
          disabled={!data?.total}
          onClick={() => setConfirming(true)}
        >
          Limpar histórico
        </button>
      }
    >
      <ConfirmDialog
        title="Limpar histórico"
        open={confirming}
        confirmLabel="Limpar"
        onConfirm={clear}
        onClose={() => setConfirming(false)}
      >
        <p>
          Todos os itens do histórico serão removidos, e isso não pode ser
          desfeito. Vídeos e legendas não são apagados, e a Fila não muda.
        </p>
      </ConfirmDialog>
      <PageState
        data={data}
        error={error}
        action={action}
        empty="O histórico está vazio."
      >
        <JobTable
          caption="Histórico de traduções"
          jobs={data?.items ?? []}
          columns={columns}
        />
        {data && <Pager data={data} onPage={setPage} />}
      </PageState>
    </Page>
  );
}

function Described({ text, detail }: Description) {
  return (
    <>
      {text}
      {detail && <div className={styles.detail}>{detail}</div>}
    </>
  );
}

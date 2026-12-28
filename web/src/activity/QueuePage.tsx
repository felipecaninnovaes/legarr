import { useState } from "react";
import { api, type Job } from "../api";
import { Page } from "../layout/Page";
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
import styles from "./QueuePage.module.css";
import { TranslateDialog } from "./TranslateDialog";
import { useAction } from "./useAction";
import { useJobs } from "./useJobs";

// A canceled job stops well before this. If it is still there, legarr went
// down before saving the cancel and started it over.
const CANCEL_TIMEOUT = 15_000;

export function QueuePage() {
  const { data, error, refresh, setPage } = useJobs("active");
  const { run, busy, ...action } = useAction(refresh);
  // A running job takes a moment to stop after it is canceled.
  const [canceling, setCanceling] = useState<ReadonlySet<string>>(new Set());

  const [translating, setTranslating] = useState(false);

  const cancel = (job: Job) =>
    run(async () => {
      const { status } = await api.cancel(job.id);
      if (status === "running") {
        setCanceling((ids) => new Set(ids).add(job.id));
        setTimeout(() => {
          setCanceling(
            (ids) => new Set([...ids].filter((id) => id !== job.id)),
          );
        }, CANCEL_TIMEOUT);
      }
      return undefined;
    });

  const columns: Column[] = [
    { header: "Vídeo", cell: (job) => <Video job={job} /> },
    {
      header: "Estado",
      cell: (job) => (
        <StatusLabel
          status={job.status}
          text={canceling.has(job.id) ? "Cancelando…" : undefined}
        />
      ),
    },
    {
      header: "Progresso",
      cell: (job) => job.status === "running" && <Progress job={job} />,
    },
    { header: "Origem", cell: (job) => job.trigger?.instance ?? "Manual" },
    { header: "Criado em", cell: (job) => <DateTime value={job.created_at} /> },
    {
      header: "Ações",
      cell: (job) => (
        <JobButton
          job={job}
          busy={busy}
          label="Cancelar"
          onClick={() => cancel(job)}
          disabled={canceling.has(job.id)}
        />
      ),
    },
  ];

  return (
    <Page
      title="Fila"
      actions={
        <button
          type="button"
          className="primary"
          onClick={() => setTranslating(true)}
        >
          Traduzir vídeo
        </button>
      }
    >
      <TranslateDialog
        open={translating}
        onClose={() => setTranslating(false)}
        onAccepted={refresh}
      />
      <PageState
        data={data}
        error={error}
        action={action}
        empty="Nenhuma tradução na fila."
      >
        <JobTable
          caption="Fila de traduções"
          jobs={data?.items ?? []}
          columns={columns}
        />
        {data && <Pager data={data} onPage={setPage} />}
      </PageState>
    </Page>
  );
}

function Progress({ job }: { job: Job }) {
  const { translated_cues: done, total_cues: total } = job;
  if (done === undefined || total === undefined) return "Preparando…";
  return (
    <div className={styles.progress}>
      <progress
        aria-label={`Progresso de ${fileName(job)}`}
        value={done}
        max={total}
      />
      <span title="falas traduzidas">{`${done}/${total}`}</span>
    </div>
  );
}

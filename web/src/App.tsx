import { useEffect } from "react";
import { HistoryPage } from "./activity/HistoryPage";
import { QueuePage } from "./activity/QueuePage";
import { Layout } from "./layout/Layout";
import { Link } from "./layout/Link";
import { Page } from "./layout/Page";
import { navigate, usePath } from "./router";

export function App() {
  return (
    <Layout>
      <Route />
    </Layout>
  );
}

function Route() {
  const path = usePath();
  switch (path) {
    case "/":
      return <Home />;
    case "/activity/queue":
      return <QueuePage />;
    case "/activity/history":
      return <HistoryPage />;
    default:
      return (
        <Page title="Página não encontrada">
          <Link href="/activity/queue">Ir para a Fila</Link>
        </Page>
      );
  }
}

function Home() {
  useEffect(() => navigate("/activity/queue", { replace: true }), []);
  return null;
}

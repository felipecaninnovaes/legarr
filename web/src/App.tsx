import { useEffect } from "react";
import { HistoryPage } from "./activity/HistoryPage";
import { QueuePage } from "./activity/QueuePage";
import { AuthGate } from "./auth/AuthGate";
import { Layout } from "./layout/Layout";
import { Link } from "./layout/Link";
import { Page } from "./layout/Page";
import { navigate, usePath } from "./router";
import { SecurityPage } from "./settings/SecurityPage";

export function App() {
  return (
    <AuthGate>
      <Layout>
        <Route />
      </Layout>
    </AuthGate>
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
    case "/settings/security":
      return <SecurityPage />;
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

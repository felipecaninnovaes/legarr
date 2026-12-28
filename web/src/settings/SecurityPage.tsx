import { Page } from "../layout/Page";
import { AccountForm } from "./AccountForm";
import { ApiKey } from "./ApiKey";
import { Sessions } from "./Sessions";

export function SecurityPage() {
  return (
    <Page title="Segurança">
      <AccountForm />
      <ApiKey />
      <Sessions />
    </Page>
  );
}

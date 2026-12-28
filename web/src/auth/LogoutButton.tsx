import { useState } from "react";
import { api } from "../api";
import { errorMessage } from "../messages";
import { useAuth } from "./AuthGate";
import styles from "./LogoutButton.module.css";

export function LogoutButton() {
  const { setStatus } = useAuth();
  const [error, setError] = useState<string>();
  async function logout() {
    setError(undefined);
    try {
      await api.logout();
      setStatus({ state: "login" });
    } catch (e) {
      setError(errorMessage(e));
    }
  }
  return (
    <div className={styles.logout}>
      <button type="button" onClick={logout}>
        Sair
      </button>
      {error && <p role="alert">{error}</p>}
    </div>
  );
}

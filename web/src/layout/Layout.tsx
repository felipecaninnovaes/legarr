import type { ReactNode } from "react";
import { LogoutButton } from "../auth/LogoutButton";
import { usePath } from "../router";
import styles from "./Layout.module.css";
import { Link } from "./Link";

const activity = [
  { href: "/activity/queue", label: "Fila" },
  { href: "/activity/history", label: "Histórico" },
];

/** The *arr frame: a sidebar on the left and the page next to it. */
export function Layout({ children }: { children: ReactNode }) {
  const path = usePath();
  return (
    <div className={styles.layout}>
      <header className={styles.sidebar}>
        <Link href="/activity/queue" className={styles.brand}>
          legarr
        </Link>
        <nav aria-label="Principal">
          <h2 className={styles.section}>Atividade</h2>
          <ul className={styles.links}>
            {activity.map(({ href, label }) => (
              <li key={href}>
                <Link
                  href={href}
                  className={styles.link}
                  aria-current={path === href ? "page" : undefined}
                >
                  {label}
                </Link>
              </li>
            ))}
          </ul>
        </nav>
        <LogoutButton />
      </header>
      {children}
    </div>
  );
}

import { Fragment, type ReactNode } from "react";
import { LogoutButton } from "../auth/LogoutButton";
import { usePath } from "../router";
import styles from "./Layout.module.css";
import { Link } from "./Link";

const sections = [
  {
    title: "Atividade",
    links: [
      { href: "/activity/queue", label: "Fila" },
      { href: "/activity/history", label: "Histórico" },
    ],
  },
  {
    title: "Configurações",
    links: [{ href: "/settings/security", label: "Segurança" }],
  },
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
          {sections.map(({ title, links }) => (
            <Fragment key={title}>
              <h2 className={styles.section}>{title}</h2>
              <ul className={styles.links}>
                {links.map(({ href, label }) => (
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
            </Fragment>
          ))}
        </nav>
        <LogoutButton />
      </header>
      {children}
    </div>
  );
}

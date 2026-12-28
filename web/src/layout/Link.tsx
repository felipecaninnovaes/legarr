import type { ComponentProps, MouseEvent } from "react";
import { navigate } from "../router";

/** A link that navigates without reloading the page. */
export function Link({
  href,
  ...props
}: ComponentProps<"a"> & { href: string }) {
  function onClick(e: MouseEvent) {
    // The browser handles new tabs, new windows and downloads.
    if (e.button !== 0 || e.ctrlKey || e.metaKey || e.shiftKey || e.altKey)
      return;
    e.preventDefault();
    navigate(href);
  }
  return <a {...props} href={href} onClick={onClick} />;
}

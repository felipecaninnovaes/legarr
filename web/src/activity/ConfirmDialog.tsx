import type { ReactNode } from "react";
import { Dialog, DialogButtons } from "../layout/Dialog";

type Props = {
  title: string;
  open: boolean;
  confirmLabel: string;
  onConfirm: () => void;
  onClose: () => void;
  children: ReactNode;
};

/** Asks before something that cannot be undone. */
export function ConfirmDialog({
  title,
  open,
  confirmLabel,
  onConfirm,
  onClose,
  children,
}: Props) {
  return (
    <Dialog title={title} open={open} onClose={onClose}>
      {children}
      <DialogButtons>
        <button type="button" onClick={onClose}>
          Voltar
        </button>
        <button
          type="button"
          className="danger"
          onClick={() => {
            onClose();
            onConfirm();
          }}
        >
          {confirmLabel}
        </button>
      </DialogButtons>
    </Dialog>
  );
}

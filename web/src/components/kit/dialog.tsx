import * as RD from "@radix-ui/react-dialog";
import { TriangleAlert, X } from "lucide-react";
import { AnimatePresence, motion } from "motion/react";
import { useEffect, useState, type ReactNode } from "react";
import { cn } from "../../lib/utils";
import { Button } from "./button";
import { Input } from "./field";
import { ease } from "./motion";

export interface DialogProps {
  open: boolean;
  onOpenChange: (v: boolean) => void;
  title: string;
  description?: ReactNode;
  children: ReactNode;
  // wide — широкое окно для форм в две колонки.
  wide?: boolean;
}

// Dialog — окно по центру на широком экране и лист снизу на телефоне.
export function Dialog({ open, onOpenChange, title, description, children, wide }: DialogProps) {
  return (
    <RD.Root open={open} onOpenChange={onOpenChange}>
      <AnimatePresence>
        {open && (
          <RD.Portal forceMount>
            <RD.Overlay asChild forceMount>
              <motion.div className="fixed inset-0 z-50 flex items-end justify-center bg-black/45 backdrop-blur-[2px] sm:items-center sm:p-4" initial={{ opacity: 0 }} animate={{ opacity: 1 }} exit={{ opacity: 0 }} transition={{ duration: 0.16 }}>
                <RD.Content
                  asChild
                  forceMount
                  onOpenAutoFocus={(e) => {
                    // Фокус ставится в первое поле ввода, а не на кнопку закрытия.
                    const field = (e.currentTarget as HTMLElement).querySelector<HTMLElement>("input:not([disabled]), textarea:not([disabled])");
                    if (field) {
                      e.preventDefault();
                      field.focus();
                    }
                  }}
                >
                  <motion.div
                    className={cn("flex max-h-[92dvh] w-full flex-col bg-card shadow-l4 outline-none max-sm:rounded-t-2xl max-sm:pb-[env(safe-area-inset-bottom)] sm:rounded-xl sm:border sm:border-border", wide ? "sm:max-w-[640px]" : "sm:max-w-[460px]")}
                    initial={{ opacity: 0, y: 24, scale: 0.98 }}
                    animate={{ opacity: 1, y: 0, scale: 1 }}
                    exit={{ opacity: 0, y: 12, scale: 0.98 }}
                    transition={{ duration: 0.22, ease }}
                  >
                    <div className="flex items-start gap-3 px-5 pb-1 pt-4">
                      <div className="min-w-0 flex-1">
                        <RD.Title className="text-15 font-medium">{title}</RD.Title>
                        {description ? <RD.Description className="mt-1 text-13 text-muted-foreground">{description}</RD.Description> : <RD.Description className="sr-only">{title}</RD.Description>}
                      </div>
                      <RD.Close asChild>
                        <Button variant="ghost" size="icon" aria-label="Закрыть" className="-mr-2 -mt-1 text-muted-foreground">
                          <X />
                        </Button>
                      </RD.Close>
                    </div>
                    <div className="min-h-0 flex-1 overflow-y-auto px-5 pb-5 pt-3">{children}</div>
                  </motion.div>
                </RD.Content>
              </motion.div>
            </RD.Overlay>
          </RD.Portal>
        )}
      </AnimatePresence>
    </RD.Root>
  );
}

// DialogFooter — ряд кнопок внизу окна.
export function DialogFooter({ children }: { children: ReactNode }) {
  return <div className="mt-5 flex flex-col-reverse gap-2 sm:flex-row sm:justify-end">{children}</div>;
}

export interface ConfirmDialogProps {
  open: boolean;
  onOpenChange: (v: boolean) => void;
  title: string;
  body: ReactNode;
  // confirm — подпись кнопки подтверждения.
  confirm: string;
  onConfirm: () => Promise<void> | void;
  // typeToConfirm — название, которое нужно ввести, чтобы кнопка стала доступна.
  // Для необратимых действий: удаление, отзыв ключа.
  typeToConfirm?: string;
  danger?: boolean;
}

// ConfirmDialog — подтверждение действия. Заменяет window.confirm.
export function ConfirmDialog({ open, onOpenChange, title, body, confirm, onConfirm, typeToConfirm, danger = true }: ConfirmDialogProps) {
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [typed, setTyped] = useState("");
  useEffect(() => {
    if (open) {
      setTyped("");
      setError("");
    }
  }, [open]);
  const ready = !typeToConfirm || typed.trim() === typeToConfirm;
  const run = async () => {
    if (!ready) return;
    setBusy(true);
    setError("");
    try {
      await onConfirm();
      onOpenChange(false);
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
    } finally {
      setBusy(false);
    }
  };
  return (
    <Dialog open={open} onOpenChange={onOpenChange} title={title}>
      <form
        onSubmit={(e) => {
          e.preventDefault();
          run();
        }}
      >
        <div className="flex gap-3">
          {danger && (
            <div className="flex size-8 shrink-0 items-center justify-center rounded-full bg-block/10 text-block">
              <TriangleAlert className="size-4" />
            </div>
          )}
          <div className="min-w-0 flex-1 text-13 text-muted-foreground">{body}</div>
        </div>
        {typeToConfirm && (
          <label className="mt-4 block space-y-1.5">
            <span className="block text-13">
              Для подтверждения введите <span className="select-all rounded bg-accent px-1 py-0.5 font-mono text-12 font-medium text-foreground">{typeToConfirm}</span>
            </span>
            <Input autoFocus value={typed} onChange={(e) => setTyped(e.target.value)} autoComplete="off" spellCheck={false} placeholder={typeToConfirm} />
          </label>
        )}
        {error && (
          <div role="alert" className="mt-3 rounded-lg bg-block/10 px-3 py-2 text-13 text-block">
            {error}
          </div>
        )}
        <DialogFooter>
          <Button variant="outline" onClick={() => onOpenChange(false)}>
            Отмена
          </Button>
          <Button type="submit" variant={danger ? "danger" : "default"} busy={busy} disabled={!ready}>
            {confirm}
          </Button>
        </DialogFooter>
      </form>
    </Dialog>
  );
}

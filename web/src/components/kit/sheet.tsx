import * as RD from "@radix-ui/react-dialog";
import { X } from "lucide-react";
import { AnimatePresence, motion } from "motion/react";
import type { ReactNode } from "react";
import { cn } from "../../lib/utils";
import { Button } from "./button";

export interface SheetProps {
  open: boolean;
  onOpenChange: (v: boolean) => void;
  title: string;
  description?: ReactNode;
  children: ReactNode;
  side?: "left" | "right";
  // bare — без шапки и отступов: содержимое занимает панель целиком (например, меню разделов).
  bare?: boolean;
  className?: string;
}

// Sheet — боковая панель, выезжающая поверх страницы.
export function Sheet({ open, onOpenChange, title, description, children, side = "right", bare, className }: SheetProps) {
  const from = side === "left" ? "-100%" : "100%";
  return (
    <RD.Root open={open} onOpenChange={onOpenChange}>
      <AnimatePresence>
        {open && (
          <RD.Portal forceMount>
            <RD.Overlay asChild forceMount>
              <motion.div className="fixed inset-0 z-50 bg-black/45 backdrop-blur-[2px]" initial={{ opacity: 0 }} animate={{ opacity: 1 }} exit={{ opacity: 0 }} transition={{ duration: 0.18 }} />
            </RD.Overlay>
            <RD.Content asChild forceMount>
              <motion.div
                className={cn("fixed inset-y-0 z-50 flex w-[420px] max-w-[88vw] flex-col bg-card shadow-l4 outline-none", side === "left" ? "left-0 border-r border-border" : "right-0 border-l border-border", className)}
                initial={{ x: from }}
                animate={{ x: 0 }}
                exit={{ x: from }}
                transition={{ duration: 0.28, ease: [0.32, 0.72, 0, 1] }}
              >
                {bare ? (
                  <>
                    <RD.Title className="sr-only">{title}</RD.Title>
                    <RD.Description className="sr-only">{description ?? title}</RD.Description>
                    {children}
                  </>
                ) : (
                  <>
                    <div className="flex items-start gap-3 border-b border-border px-5 py-4">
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
                    <div className="min-h-0 flex-1 overflow-y-auto p-5">{children}</div>
                  </>
                )}
              </motion.div>
            </RD.Content>
          </RD.Portal>
        )}
      </AnimatePresence>
    </RD.Root>
  );
}

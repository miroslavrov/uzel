import * as RM from "@radix-ui/react-dropdown-menu";
import type { ReactNode } from "react";
import { cn } from "../../lib/utils";
import { popClass } from "./popover";

export type MenuEntry =
  | { label: ReactNode; icon?: ReactNode; onSelect: () => void; danger?: boolean; disabled?: boolean; shortcut?: string }
  | { separator: true }
  | { heading: ReactNode };

// Menu — выпадающее меню действий. items — пункты, разделители и заголовки групп.
export function Menu({ trigger, items, align = "end", side = "bottom", className }: { trigger: ReactNode; items: MenuEntry[]; align?: "start" | "center" | "end"; side?: "top" | "bottom" | "left" | "right"; className?: string }) {
  return (
    <RM.Root>
      <RM.Trigger asChild>{trigger}</RM.Trigger>
      <RM.Portal>
        <RM.Content align={align} side={side} sideOffset={6} collisionPadding={8} className={cn(popClass, "min-w-[180px] p-1", className)}>
          {items.map((it, i) =>
            "separator" in it ? (
              <RM.Separator key={i} className="-mx-1 my-1 h-px bg-border" />
            ) : "heading" in it ? (
              <RM.Label key={i} className="px-2 py-1.5 text-12 text-muted-foreground">
                {it.heading}
              </RM.Label>
            ) : (
              <RM.Item
                key={i}
                disabled={it.disabled}
                onSelect={it.onSelect}
                className={cn(
                  "flex cursor-default select-none items-center gap-2 rounded-md px-2 py-1.5 text-13 outline-none data-[disabled]:opacity-50 data-[highlighted]:bg-accent touch:py-2.5 touch:text-14 [&_svg]:size-3.5 [&_svg]:shrink-0",
                  it.danger ? "text-destructive" : "[&_svg]:text-muted-foreground",
                )}
              >
                {it.icon}
                <span className="min-w-0 flex-1 truncate">{it.label}</span>
                {it.shortcut && <kbd className="ml-4 font-sans text-11 text-muted-foreground">{it.shortcut}</kbd>}
              </RM.Item>
            ),
          )}
        </RM.Content>
      </RM.Portal>
    </RM.Root>
  );
}

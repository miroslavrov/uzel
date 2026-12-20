import * as RP from "@radix-ui/react-popover";
import type { ReactNode } from "react";
import { cn } from "../../lib/utils";

export const popClass = "kit-pop wax z-[60] rounded-lg outline-none";

export interface PopoverProps {
  // trigger — элемент, по нажатию на который открывается окно (обычно Button).
  trigger: ReactNode;
  children: ReactNode;
  open?: boolean;
  onOpenChange?: (v: boolean) => void;
  align?: "start" | "center" | "end";
  side?: "top" | "bottom" | "left" | "right";
  className?: string;
}

// Popover — всплывающее окно с произвольным содержимым рядом с элементом.
export function Popover({ trigger, children, open, onOpenChange, align = "start", side = "bottom", className }: PopoverProps) {
  return (
    <RP.Root open={open} onOpenChange={onOpenChange}>
      <RP.Trigger asChild>{trigger}</RP.Trigger>
      <RP.Portal>
        <RP.Content align={align} side={side} sideOffset={6} collisionPadding={8} className={cn(popClass, "p-3", className)}>
          {children}
        </RP.Content>
      </RP.Portal>
    </RP.Root>
  );
}

export const PopoverClose = RP.Close;

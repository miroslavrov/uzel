import * as RT from "@radix-ui/react-tooltip";
import type { ReactNode } from "react";

// Tooltip — подсказка при наведении и при фокусе с клавиатуры. Заменяет атрибут title.
// Внутри должен быть один элемент, способный получить фокус (кнопка, ссылка, span с tabIndex).
export function Tooltip({ content, children, side = "top" }: { content: ReactNode; children: ReactNode; side?: "top" | "bottom" | "left" | "right" }) {
  if (!content) return <>{children}</>;
  return (
    <RT.Provider delayDuration={250} skipDelayDuration={300}>
      <RT.Root>
        <RT.Trigger asChild>{children}</RT.Trigger>
        <RT.Portal>
          <RT.Content side={side} sideOffset={6} collisionPadding={8} className="kit-pop z-[70] max-w-[280px] rounded-md bg-foreground px-2 py-1 text-12 text-background shadow-l3">
            {content}
          </RT.Content>
        </RT.Portal>
      </RT.Root>
    </RT.Provider>
  );
}

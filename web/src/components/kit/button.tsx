import { Slot } from "@radix-ui/react-slot";
import { Check, Copy, Loader2 } from "lucide-react";
import { forwardRef, useState, type ButtonHTMLAttributes } from "react";
import { cn } from "../../lib/utils";

export type ButtonVariant = "default" | "brand" | "ghost" | "outline" | "danger" | "danger-outline";
export type ButtonSize = "sm" | "default" | "lg" | "icon";

const variants: Record<ButtonVariant, string> = {
  default: "bg-primary text-primary-foreground hover:opacity-90",
  brand: "bg-brand text-white hover:opacity-90",
  ghost: "hover:bg-accent",
  outline: "border border-border bg-card shadow-l1 hover:bg-accent",
  danger: "bg-destructive text-white hover:opacity-90",
  "danger-outline": "border border-border bg-transparent text-destructive hover:bg-destructive/10",
};

const sizes: Record<ButtonSize, string> = {
  sm: "h-7 px-2.5 text-12 touch:h-9",
  default: "h-8 px-3 text-13 touch:h-10 touch:px-3.5",
  lg: "h-10 px-4 text-14",
  icon: "size-8 text-13 touch:size-10",
};

export interface ButtonProps extends ButtonHTMLAttributes<HTMLButtonElement> {
  variant?: ButtonVariant;
  size?: ButtonSize;
  // busy: идёт отправка — кнопка недоступна и показывает индикатор.
  busy?: boolean;
  // asChild: стиль кнопки применяется к вложенному элементу (например, ссылке).
  asChild?: boolean;
}

export const Button = forwardRef<HTMLButtonElement, ButtonProps>(({ className, variant = "default", size = "default", busy, asChild, children, disabled, type, ...props }, ref) => {
  const Comp = asChild ? Slot : "button";
  return (
    <Comp
      ref={ref}
      type={asChild ? undefined : (type ?? "button")}
      disabled={disabled || busy}
      className={cn(
        "inline-flex shrink-0 select-none items-center justify-center gap-1.5 whitespace-nowrap rounded-md font-medium transition-[background-color,opacity,transform,box-shadow] duration-150 active:scale-[0.97] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring/60 disabled:pointer-events-none disabled:opacity-50 motion-reduce:active:scale-100 [&_svg]:size-3.5 [&_svg]:shrink-0",
        sizes[size],
        variants[variant],
        className,
      )}
      {...props}
    >
      {asChild ? (
        children
      ) : (
        <>
          {busy && <Loader2 className="animate-spin" />}
          {children}
        </>
      )}
    </Comp>
  );
});
Button.displayName = "Button";

// CopyButton копирует текст в буфер обмена и на полторы секунды подтверждает это.
export function CopyButton({ text, label = "Скопировать", variant = "outline", size, className }: { text: string; label?: string; variant?: ButtonVariant; size?: ButtonSize; className?: string }) {
  const [done, setDone] = useState(false);
  return (
    <Button
      variant={variant}
      size={size}
      className={className}
      aria-label={size === "icon" ? label : undefined}
      onClick={async () => {
        await navigator.clipboard.writeText(text);
        setDone(true);
        setTimeout(() => setDone(false), 1500);
      }}
    >
      {done ? <Check /> : <Copy />}
      {size !== "icon" && (done ? "Скопировано" : label)}
    </Button>
  );
}

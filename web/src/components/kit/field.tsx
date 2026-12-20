import { Eye, EyeOff, Search, X } from "lucide-react";
import { forwardRef, useId, useState, type InputHTMLAttributes, type KeyboardEvent, type ReactNode, type TextareaHTMLAttributes } from "react";
import { cn } from "../../lib/utils";

export const fieldClass =
  "h-8 w-full min-w-0 rounded-md border border-border bg-background px-2.5 text-13 outline-none transition-[border-color,box-shadow] duration-150 placeholder:text-disabled hover:border-foreground/20 focus-visible:border-ring focus-visible:ring-2 focus-visible:ring-ring/25 disabled:pointer-events-none disabled:opacity-50 aria-[invalid=true]:border-block aria-[invalid=true]:ring-block/20 touch:h-10 touch:text-[16px]";

export interface InputProps extends InputHTMLAttributes<HTMLInputElement> {
  // invalid подсвечивает поле как ошибочное.
  invalid?: boolean;
}

export const Input = forwardRef<HTMLInputElement, InputProps>(({ className, invalid, ...props }, ref) => <input ref={ref} aria-invalid={invalid || undefined} className={cn(fieldClass, className)} {...props} />);
Input.displayName = "Input";

export const Textarea = forwardRef<HTMLTextAreaElement, TextareaHTMLAttributes<HTMLTextAreaElement> & { invalid?: boolean }>(({ className, invalid, ...props }, ref) => (
  <textarea ref={ref} aria-invalid={invalid || undefined} className={cn(fieldClass, "h-auto min-h-24 resize-y py-2 leading-5", className)} {...props} />
));
Textarea.displayName = "Textarea";

// PasswordInput — поле пароля с кнопкой «показать».
export const PasswordInput = forwardRef<HTMLInputElement, InputProps>(({ className, ...props }, ref) => {
  const [shown, setShown] = useState(false);
  return (
    <div className="relative">
      <Input ref={ref} type={shown ? "text" : "password"} className={cn("pr-9", className)} {...props} />
      <button type="button" tabIndex={-1} aria-label={shown ? "Скрыть пароль" : "Показать пароль"} onClick={() => setShown(!shown)} className="absolute inset-y-0 right-0 flex w-9 items-center justify-center text-muted-foreground hover:text-foreground">
        {shown ? <EyeOff className="size-3.5" /> : <Eye className="size-3.5" />}
      </button>
    </div>
  );
});
PasswordInput.displayName = "PasswordInput";

// SearchInput — поле поиска со значком и кнопкой очистки.
export function SearchInput({ value, onChange, placeholder = "Поиск", className }: { value: string; onChange: (v: string) => void; placeholder?: string; className?: string }) {
  return (
    <div className={cn("relative", className)}>
      <Search className="pointer-events-none absolute left-2.5 top-1/2 size-3.5 -translate-y-1/2 text-muted-foreground" />
      <Input value={value} onChange={(e) => onChange(e.target.value)} placeholder={placeholder} aria-label={placeholder} className="px-8" />
      {value && (
        <button type="button" aria-label="Очистить" onClick={() => onChange("")} className="absolute inset-y-0 right-0 flex w-8 items-center justify-center text-muted-foreground hover:text-foreground">
          <X className="size-3.5" />
        </button>
      )}
    </div>
  );
}

// Field — подпись, поле, пояснение и текст ошибки. Ошибка заменяет пояснение.
// as="div" нужен, когда внутри не одно поле ввода, а составной элемент (Select, DatePicker).
export function Field({ label, hint, error, children, className, as = "label" }: { label: ReactNode; hint?: ReactNode; error?: string; children: ReactNode; className?: string; as?: "label" | "div" }) {
  const id = useId();
  const Comp = as;
  return (
    <Comp className={cn("block space-y-1.5", className)} role={as === "div" ? "group" : undefined} aria-labelledby={as === "div" ? id : undefined}>
      <span id={id} className="block text-13 font-medium">
        {label}
      </span>
      {children}
      {error ? (
        <span role="alert" className="block text-12 text-block">
          {error}
        </span>
      ) : (
        hint && <span className="block text-12 text-muted-foreground">{hint}</span>
      )}
    </Comp>
  );
}

// TagInput — список коротких значений: ввод через Enter или запятую.
export function TagInput({ value, onChange, placeholder, mono }: { value: string[]; onChange: (v: string[]) => void; placeholder: string; mono?: boolean }) {
  const [draft, setDraft] = useState("");
  const commit = () => {
    const parts = draft
      .split(/[,\n]/)
      .map((s) => s.trim())
      .filter(Boolean);
    if (parts.length) onChange([...value, ...parts.filter((p) => !value.includes(p))]);
    setDraft("");
  };
  const onKey = (e: KeyboardEvent<HTMLInputElement>) => {
    if (e.key === "Enter" || e.key === ",") {
      e.preventDefault();
      commit();
    } else if (e.key === "Backspace" && !draft && value.length) {
      onChange(value.slice(0, -1));
    }
  };
  return (
    <div className="flex min-h-8 w-full flex-wrap items-center gap-1 rounded-md border border-border bg-background p-1 transition-[border-color,box-shadow] focus-within:border-ring focus-within:ring-2 focus-within:ring-ring/25">
      {value.map((v) => (
        <span key={v} className={cn("inline-flex h-6 max-w-full items-center gap-1 rounded-[5px] bg-accent pl-1.5 pr-0.5 text-12", mono && "font-mono")}>
          <span className="truncate">{v}</span>
          <button type="button" aria-label={`Убрать ${v}`} onClick={() => onChange(value.filter((x) => x !== v))} className="inline-flex size-5 items-center justify-center rounded text-muted-foreground hover:bg-tint hover:text-foreground">
            <X className="size-3" />
          </button>
        </span>
      ))}
      <input
        value={draft}
        onChange={(e) => setDraft(e.target.value)}
        onKeyDown={onKey}
        onBlur={commit}
        placeholder={value.length ? "" : placeholder}
        aria-label={placeholder}
        className={cn("h-6 min-w-[120px] flex-1 bg-transparent px-1.5 text-13 outline-none placeholder:text-disabled touch:text-[16px]", mono && "font-mono")}
      />
    </div>
  );
}

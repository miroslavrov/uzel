import { Toaster as Sonner, toast } from "sonner";

export { toast };

// Toaster ставится один раз в корне приложения. Сообщения показываются вызовом toast.success("…"), toast.error("…").
export function Toaster() {
  const dark = typeof document !== "undefined" && document.documentElement.classList.contains("dark");
  return (
    <Sonner
      theme={dark ? "dark" : "light"}
      position="bottom-right"
      closeButton
      gap={8}
      toastOptions={{
        unstyled: false,
        style: { background: "var(--card)", color: "var(--foreground)", border: "1px solid var(--border)", boxShadow: "var(--shadow-l3)", fontFamily: "var(--font-sans)", fontSize: 13, borderRadius: 10 },
      }}
    />
  );
}

// notifyError показывает ошибку запроса к шлюзу.
export function notifyError(e: unknown) {
  toast.error(e instanceof Error ? e.message : String(e));
}

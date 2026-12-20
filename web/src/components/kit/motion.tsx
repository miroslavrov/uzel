import { animate, AnimatePresence, motion, MotionConfig, useInView, useReducedMotion } from "motion/react";
import { useEffect, useRef, useState, type ReactNode } from "react";
import { cn } from "../../lib/utils";

export { AnimatePresence, motion, useReducedMotion };

export const ease = [0.23, 1, 0.32, 1] as const;

// MotionRoot включает уважение к системной настройке «уменьшить движение»
// для всех анимаций внутри: перемещения и масштаб отключаются, остаётся только проявление.
export function MotionRoot({ children }: { children: ReactNode }) {
  return <MotionConfig reducedMotion="user">{children}</MotionConfig>;
}

// PageTransition — плавное появление содержимого при смене страницы. id — путь страницы.
export function PageTransition({ id, children, className }: { id: string; children: ReactNode; className?: string }) {
  return (
    <motion.div key={id} className={className} initial={{ opacity: 0, y: 8 }} animate={{ opacity: 1, y: 0 }} transition={{ duration: 0.22, ease }}>
      {children}
    </motion.div>
  );
}

// useHotkey вызывает действие по сочетанию Ctrl (или ⌘) + клавиша.
export function useHotkey(key: string, action: () => void) {
  const fn = useRef(action);
  fn.current = action;
  useEffect(() => {
    const on = (e: KeyboardEvent) => {
      if ((e.ctrlKey || e.metaKey) && !e.altKey && (e.key.toLowerCase() === key || e.code === "Key" + key.toUpperCase())) {
        e.preventDefault();
        fn.current();
      }
    };
    window.addEventListener("keydown", on);
    return () => window.removeEventListener("keydown", on);
  }, [key]);
}

// Stagger и StaggerItem — появление списка или сетки карточек по очереди.
export function Stagger({ children, className, gap = 0.035 }: { children: ReactNode; className?: string; gap?: number }) {
  return (
    <motion.div className={className} initial="hidden" animate="shown" variants={{ hidden: {}, shown: { transition: { staggerChildren: gap } } }}>
      {children}
    </motion.div>
  );
}

export function StaggerItem({ children, className }: { children: ReactNode; className?: string }) {
  return (
    <motion.div className={className} variants={{ hidden: { opacity: 0, y: 8 }, shown: { opacity: 1, y: 0, transition: { duration: 0.28, ease } } }}>
      {children}
    </motion.div>
  );
}

// Reveal — появление блока, когда он попадает в окно просмотра (для длинных страниц).
export function Reveal({ children, className, delay = 0 }: { children: ReactNode; className?: string; delay?: number }) {
  return (
    <motion.div className={className} initial={{ opacity: 0, y: 16 }} whileInView={{ opacity: 1, y: 0 }} viewport={{ once: true, margin: "-60px" }} transition={{ duration: 0.5, ease, delay }}>
      {children}
    </motion.div>
  );
}

// HoverCard — карточка, которая слегка приподнимается при наведении.
export function HoverCard({ children, className, onClick }: { children: ReactNode; className?: string; onClick?: () => void }) {
  return (
    <motion.div onClick={onClick} whileHover={{ y: -2 }} transition={{ duration: 0.18, ease }} className={cn("rounded-xl border border-border bg-card transition-shadow hover:shadow-l3", onClick && "cursor-pointer", className)}>
      {children}
    </motion.div>
  );
}

// Counter — число, которое «досчитывается» до значения. format превращает число в текст.
export function Counter({ value, format = (v) => Math.round(v).toLocaleString("ru-RU"), className, duration = 0.8 }: { value: number; format?: (v: number) => string; className?: string; duration?: number }) {
  const ref = useRef<HTMLSpanElement>(null);
  const seen = useInView(ref, { once: true });
  const reduced = useReducedMotion();
  const from = useRef(0);
  const [shown, setShown] = useState(reduced ? value : 0);
  useEffect(() => {
    if (!seen) return;
    if (reduced) {
      setShown(value);
      return;
    }
    const c = animate(from.current, value, { duration, ease, onUpdate: setShown });
    from.current = value;
    return () => c.stop();
  }, [value, seen, reduced, duration]);
  return (
    <span ref={ref} className={cn("tabular-nums", className)}>
      {format(shown)}
    </span>
  );
}

// useKept запоминает последнее непустое значение. Нужен окнам, которые открыты, пока значение задано:
// во время закрытия окно продолжает показывать прежние данные, а не пустоту.
export function useKept<T>(value: T | null | undefined): T | null {
  const ref = useRef<T | null>(value ?? null);
  if (value != null) ref.current = value;
  return ref.current;
}

import { useCallback, useEffect, useRef, useState } from "react";
import { Spinner } from "./states";

// useInfinite показывает длинный список частями: следующая часть добавляется,
// когда пользователь докручивает до конца. Возвращает видимую часть и элемент-«маяк»,
// который нужно поставить после списка.
//   const { visible, sentinel } = useInfinite(rows, 30);
//   {visible.map(...)}{sentinel}
// onMore вызывается, когда показано всё загруженное, — для подгрузки следующей страницы с сервера.
export function useInfinite<T>(items: T[], step = 30, onMore?: () => void) {
  const [count, setCount] = useState(step);
  const node = useRef<HTMLDivElement | null>(null);
  const more = useRef(onMore);
  more.current = onMore;
  const total = items.length;

  const grow = useCallback(() => {
    setCount((c) => {
      if (c >= total) {
        more.current?.();
        return c;
      }
      return c + step;
    });
  }, [total, step]);

  useEffect(() => {
    const el = node.current;
    if (!el) return;
    const io = new IntersectionObserver((entries) => entries.some((e) => e.isIntersecting) && grow(), { rootMargin: "200px" });
    io.observe(el);
    return () => io.disconnect();
  }, [grow, count]);

  const rest = total > count || !!onMore;
  const sentinel = rest ? (
    <div ref={node} className="flex justify-center py-4">
      <Spinner />
    </div>
  ) : null;
  return { visible: items.slice(0, count), sentinel, reset: () => setCount(step) };
}

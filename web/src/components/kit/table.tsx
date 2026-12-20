import { motion } from "motion/react";
import type { ReactNode } from "react";
import { cn } from "../../lib/utils";
import { Skeleton } from "./states";

export interface Column<T> {
  key: string;
  header: ReactNode;
  // cell возвращает содержимое ячейки для строки.
  cell: (row: T) => ReactNode;
  align?: "left" | "right";
  // className — классы ячейки: ширина, перенос, скрытие на узком экране (например, "max-sm:hidden").
  className?: string;
}

export interface DataTableProps<T> {
  columns: Column<T>[];
  rows: T[];
  rowKey: (row: T) => string;
  onRowClick?: (row: T) => void;
  // maxHeight ограничивает высоту: тело прокручивается, шапка остаётся на месте.
  maxHeight?: number | string;
  loading?: boolean;
  // empty показывается вместо строк, когда их нет.
  empty?: ReactNode;
  // footer — строка под таблицей: например, кнопка «Показать ещё».
  footer?: ReactNode;
  className?: string;
}

// DataTable — таблица с закреплённой шапкой и подсветкой строки при наведении.
export function DataTable<T>({ columns, rows, rowKey, onRowClick, maxHeight, loading, empty, footer, className }: DataTableProps<T>) {
  return (
    <div className={cn("overflow-hidden rounded-xl border border-border bg-card", className)}>
      <div className="overflow-auto" style={{ maxHeight }}>
        <table className="w-full border-separate border-spacing-0 text-13">
          <thead>
            <tr>
              {columns.map((c) => (
                <th key={c.key} scope="col" className={cn("sticky top-0 z-10 whitespace-nowrap border-b border-border bg-card px-4 py-2.5 text-12 font-medium text-muted-foreground", c.align === "right" ? "text-right" : "text-left", c.className)}>
                  {c.header}
                </th>
              ))}
            </tr>
          </thead>
          <tbody>
            {loading && !rows.length
              ? Array.from({ length: 6 }, (_, i) => (
                  <tr key={i}>
                    {columns.map((c) => (
                      <td key={c.key} className={cn("border-b border-border-soft px-4 py-3", c.className)}>
                        <Skeleton className="h-3.5 w-3/4" />
                      </td>
                    ))}
                  </tr>
                ))
              : rows.map((r, i) => (
                  <motion.tr
                    key={rowKey(r)}
                    initial={{ opacity: 0, y: 4 }}
                    animate={{ opacity: 1, y: 0 }}
                    transition={{ duration: 0.2, delay: Math.min(i, 12) * 0.02 }}
                    onClick={onRowClick && (() => onRowClick(r))}
                    tabIndex={onRowClick ? 0 : undefined}
                    onKeyDown={onRowClick && ((e) => e.key === "Enter" && onRowClick(r))}
                    className={cn("group outline-none transition-colors hover:bg-accent/50 focus-visible:bg-accent/60", onRowClick && "cursor-pointer")}
                  >
                    {columns.map((c) => (
                      <td key={c.key} className={cn("border-b border-border-soft px-4 py-2.5 align-middle group-last:border-b-0", c.align === "right" && "text-right tabular-nums", c.className)}>
                        {c.cell(r)}
                      </td>
                    ))}
                  </motion.tr>
                ))}
          </tbody>
        </table>
        {!loading && !rows.length && empty}
      </div>
      {footer && <div className="border-t border-border px-4 py-2.5">{footer}</div>}
    </div>
  );
}

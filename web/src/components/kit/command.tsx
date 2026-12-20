import { Command } from "cmdk";
import { Search } from "lucide-react";
import type { ReactNode } from "react";
import { Kbd } from "./layout";

export interface CommandItem {
  id: string;
  label: string;
  hint?: ReactNode;
  icon?: ReactNode;
  // keywords — дополнительные слова, по которым пункт находится.
  keywords?: string[];
  onSelect: () => void;
}
export interface CommandGroup {
  heading: string;
  items: CommandItem[];
}

// wordFilter — поиск по вхождению каждого слова запроса, без нечёткого совпадения по отдельным буквам.
export function wordFilter(value: string, search: string, keywords?: string[]) {
  const hay = (keywords?.length ? keywords.join(" ") : value).toLowerCase();
  return search.toLowerCase().split(/\s+/).filter(Boolean).every((w) => hay.includes(w)) ? 1 : 0;
}

// CommandPalette — палитра команд: окно с поиском по действиям и объектам.
// Открытием управляет родитель (обычно по Ctrl+K, см. useHotkey).
export function CommandPalette({ open, onOpenChange, groups, placeholder = "Поиск…", loading }: { open: boolean; onOpenChange: (v: boolean) => void; groups: CommandGroup[]; placeholder?: string; loading?: boolean }) {
  return (
    <Command.Dialog
      open={open}
      onOpenChange={onOpenChange}
      label="Палитра команд"
      loop
      filter={wordFilter}
      overlayClassName="fade-in fixed inset-0 z-50 bg-black/45 backdrop-blur-[2px]"
      contentClassName="dialog-pop wax fixed left-1/2 top-[12vh] z-50 w-[calc(100vw-24px)] max-w-[560px] -translate-x-1/2 overflow-hidden rounded-xl outline-none"
    >
      <div className="flex items-center gap-2.5 border-b border-border px-3.5">
        <Search className="size-4 shrink-0 text-muted-foreground" />
        <Command.Input placeholder={placeholder} className="h-12 min-w-0 flex-1 bg-transparent text-14 outline-none placeholder:text-muted-foreground touch:text-16" />
        <Kbd>Esc</Kbd>
      </div>
      <Command.List className="max-h-[min(60vh,420px)] overflow-y-auto p-1.5 [&_[cmdk-group-heading]]:px-2 [&_[cmdk-group-heading]]:py-1.5 [&_[cmdk-group-heading]]:text-12 [&_[cmdk-group-heading]]:text-muted-foreground">
        {loading && <Command.Loading>
          <div className="px-2 py-1.5 text-12 text-muted-foreground">Загружаем ключи и пользователей…</div>
        </Command.Loading>}
        <Command.Empty className="px-3 py-8 text-center text-13 text-muted-foreground">Ничего не найдено</Command.Empty>
        {groups
          .filter((g) => g.items.length)
          .map((g) => (
            <Command.Group key={g.heading} heading={g.heading}>
              {g.items.map((it) => (
                <Command.Item
                  key={it.id}
                  value={it.id}
                  keywords={[it.label, ...(it.keywords ?? [])]}
                  onSelect={() => {
                    onOpenChange(false);
                    it.onSelect();
                  }}
                  className="flex cursor-default select-none items-center gap-2.5 rounded-md px-2 py-2 text-13 data-[selected=true]:bg-accent touch:py-2.5 touch:text-14 [&_svg]:size-4 [&_svg]:shrink-0 [&_svg]:text-muted-foreground"
                >
                  {it.icon}
                  <span className="min-w-0 flex-1 truncate">{it.label}</span>
                  {it.hint && <span className="shrink-0 truncate text-12 text-muted-foreground">{it.hint}</span>}
                </Command.Item>
              ))}
            </Command.Group>
          ))}
      </Command.List>
    </Command.Dialog>
  );
}

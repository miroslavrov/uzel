import { Bell, BellOff, CheckCheck, FileCheck2, KeyRound, ShieldX, Wallet } from "lucide-react";
import { useEffect, useState, useSyncExternalStore } from "react";
import { Link, useNavigate } from "react-router-dom";
import { Button, Card, EmptyState as Empty, ErrorNote, Page, Spinner } from "../../components/kit";
import { Loading } from "./ui";
import { cabinet, watchNotices, type Notice } from "../../lib/api";
import { useData } from "../../lib/useData";
import { cn } from "../../lib/utils";
import "./cabinet.css";
import { Popover, Tip, useInfinite } from "./ui";

// Число непрочитанных уведомлений одно на всю панель. Соединение SSE
// открывается с первым подписчиком и закрывается с последним.
let unread = 0;
let stop: (() => void) | null = null;
const listeners = new Set<() => void>();
function setUnread(n: number) {
  if (n === unread) return;
  unread = n;
  listeners.forEach((l) => l());
}
function subscribe(l: () => void) {
  listeners.add(l);
  stop ??= watchNotices(setUnread);
  return () => {
    listeners.delete(l);
    if (listeners.size === 0) {
      stop?.();
      stop = null;
    }
  };
}
export const useUnread = () => useSyncExternalStore(subscribe, () => unread);

const kinds: Record<string, { icon: typeof Bell; tone: string }> = {
  claim: { icon: FileCheck2, tone: "text-brand bg-brand-tint" },
  key: { icon: KeyRound, tone: "text-waiting bg-waiting/12" },
  budget: { icon: Wallet, tone: "text-mask bg-mask/12" },
  block: { icon: ShieldX, tone: "text-block bg-block/12" },
};

const rel = new Intl.RelativeTimeFormat("ru", { numeric: "auto" });
function ago(iso: string) {
  const s = (new Date(iso).getTime() - Date.now()) / 1000;
  if (s > -60) return "только что";
  if (s > -3600) return rel.format(Math.round(s / 60), "minute");
  if (s > -86400) return rel.format(Math.round(s / 3600), "hour");
  return rel.format(Math.round(s / 86400), "day");
}

function NoticeItem({ n, onOpen, compact }: { n: Notice; onOpen: () => void; compact?: boolean }) {
  const k = kinds[n.kind] ?? { icon: Bell, tone: "text-muted-foreground bg-accent" };
  return (
    <button type="button" onClick={onOpen} className={cn("flex w-full items-start gap-3 text-left outline-none transition-colors hover:bg-accent/50 focus-visible:bg-accent/50", compact ? "rounded-md px-2 py-2" : "px-4 py-3")}>
      <span className={cn("flex size-7 shrink-0 items-center justify-center rounded-full", k.tone)}>
        <k.icon className="size-3.5" />
      </span>
      <span className="min-w-0 flex-1">
        <span className={cn("block text-13", !n.read_at && "font-medium")}>{n.title}</span>
        <span className={cn("block break-words text-12 text-muted-foreground", compact && "line-clamp-2")}>{n.body}</span>
        <span className="mt-0.5 block text-11 text-muted-foreground">{ago(n.time)}</span>
      </span>
      {!n.read_at && <span className="mt-1.5 size-2 shrink-0 rounded-full bg-brand" aria-label="Не прочитано" />}
    </button>
  );
}

// Открытие уведомления отмечает его прочитанным и ведёт в связанный раздел.
function useOpen(after?: () => void) {
  const navigate = useNavigate();
  return async (n: Notice) => {
    if (!n.read_at) {
      try {
        setUnread((await cabinet.readNotices([n.id])).unread);
      } catch {
        // отметка не поставилась: переход всё равно выполняется
      }
    }
    after?.();
    if (n.link) navigate(n.link);
  };
}

// NoticeBell — колокольчик со счётчиком и последними уведомлениями.
export function NoticeBell() {
  const count = useUnread();
  const [open, setOpen] = useState(false);
  const list = useData(() => (open ? cabinet.notices(undefined, 6) : Promise.resolve(null)), [open, count]);
  const openNotice = useOpen(() => setOpen(false));
  return (
    <Popover
      open={open}
      onOpenChange={setOpen}
      align="end"
      className="w-[340px] max-w-[calc(100vw-16px)]"
      trigger={
        <Button variant="ghost" size="icon" aria-label={count ? `Уведомления, непрочитанных: ${count}` : "Уведомления"} className="relative text-muted-foreground hover:text-foreground">
          <Bell />
          {count > 0 && (
            <span key={count} className="badge-in absolute right-0.5 top-0.5 flex h-3.5 min-w-3.5 items-center justify-center rounded-full bg-block px-1 text-[9px] font-semibold leading-none text-white">
              {count > 99 ? "99+" : count}
            </span>
          )}
        </Button>
      }
    >
      <div className="flex items-center gap-2 px-3 pb-1 pt-2.5">
        <span className="flex-1 text-13 font-medium">Уведомления</span>
        {count > 0 && (
          <Tip text="Отметить все прочитанными">
            <button
              type="button"
              aria-label="Отметить все прочитанными"
              onClick={async () => {
                setUnread((await cabinet.readNotices("all")).unread);
                list.reload();
              }}
              className="flex size-7 items-center justify-center rounded-md text-muted-foreground outline-none hover:bg-accent hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring/60"
            >
              <CheckCheck className="size-3.5" />
            </button>
          </Tip>
        )}
      </div>
      <div className="max-h-[360px] overflow-y-auto p-1">
        {!list.data ? (
          <div className="flex justify-center py-6">
            <Spinner />
          </div>
        ) : list.data.notices.length === 0 ? (
          <div className="px-3 py-6 text-center text-13 text-muted-foreground">Уведомлений пока нет</div>
        ) : (
          list.data.notices.map((n) => <NoticeItem key={n.id} n={n} compact onOpen={() => openNotice(n)} />)
        )}
      </div>
      <Link to="/cabinet/notices" onClick={() => setOpen(false)} className="block border-t border-border px-3 py-2 text-center text-13 text-brand hover:underline">
        Все уведомления
      </Link>
    </Popover>
  );
}

const PAGE = 30;

// NoticeCenter — центр уведомлений: весь список с догрузкой по мере прокрутки.
export function NoticeCenter() {
  const count = useUnread();
  const list = useInfinite<Notice>(
    (before) => cabinet.notices(before, PAGE).then((r) => r.notices),
    (n) => n.time,
    PAGE,
    [],
  );
  // Пришло новое уведомление, пока страница открыта: список перечитывается.
  const [seen, setSeen] = useState(count);
  useEffect(() => {
    if (count > seen) list.reload();
    setSeen(count);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [count]);
  const open = useOpen();
  const now = new Date().toISOString();

  return (
    <Page
      title="Уведомления"
      description="Решения по заявкам, истекающие ключи, расход бюджета и отклонённые запросы. Новые уведомления приходят сразу, пока панель открыта."
      actions={
        <Button
          variant="outline"
          disabled={count === 0}
          onClick={async () => {
            setUnread((await cabinet.readNotices("all")).unread);
            list.setItems((items) => items.map((n) => (n.read_at ? n : { ...n, read_at: now })));
          }}
        >
          <CheckCheck /> Прочитать все
        </Button>
      }
    >
      <ErrorNote>{list.error}</ErrorNote>
      <div>
        <Card className="overflow-hidden">
          {list.items.length === 0 && list.state === "loading" ? (
            <Loading />
          ) : list.items.length === 0 ? (
            !list.error && <Empty icon={<BellOff />} title="Уведомлений нет" hint="Здесь появятся решения по заявкам, предупреждения о бюджете и ключах." />
          ) : (
            <div className="divide-y divide-border">
              {list.items.map((n) => (
                <NoticeItem
                  key={n.id}
                  n={n}
                  onOpen={async () => {
                    await open(n);
                    list.setItems((items) => items.map((x) => (x.id === n.id && !x.read_at ? { ...x, read_at: now } : x)));
                  }}
                />
              ))}
            </div>
          )}
        </Card>
        <div ref={list.sentinel} className="flex h-10 items-center justify-center">
          {list.items.length > 0 && list.state === "loading" && <Spinner />}
        </div>
      </div>
    </Page>
  );
}

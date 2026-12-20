# kit — библиотека компонентов панели

Компоненты построены на Radix UI и оформлены переменными из `web/src/index.css`, поэтому светлая и тёмная тема работают без дополнительных усилий. Системных элементов браузера в панели нет: вместо `<select>`, `input type="date"`, `alert`, `confirm`, `prompt` и атрибута `title` используйте компоненты отсюда.

Всё импортируется из одного места:

```tsx
import { Button, Select, DatePicker, ConfirmDialog, toast } from "../components/kit";
```

Общие правила:

- у полей выбора одинаковые свойства: `value` и `onChange(value)`; `onChange` получает само значение, а не событие;
- даты передаются строками `ГГГГ-ММ-ДД`, пустая строка — «не выбрано»;
- окна управляются снаружи: `open` и `onOpenChange`;
- анимации сами отключаются при системной настройке «уменьшить движение».

## Что есть

| Задача | Компонент | Файл |
| --- | --- | --- |
| Кнопка, кнопка копирования | `Button`, `CopyButton` | `button.tsx` |
| Поля ввода | `Input`, `Textarea`, `PasswordInput`, `SearchInput`, `TagInput`, `Field` | `field.tsx` |
| Выпадающий список | `Select` | `select.tsx` |
| Список с поиском | `Combobox` | `combobox.tsx` |
| Меню действий | `Menu` | `menu.tsx` |
| Окно, подтверждение | `Dialog`, `DialogFooter`, `ConfirmDialog` | `dialog.tsx` |
| Боковая панель | `Sheet` | `sheet.tsx` |
| Подсказка | `Tooltip` | `tooltip.tsx` |
| Всплывающее окно | `Popover`, `PopoverClose` | `popover.tsx` |
| Вкладки, выбор из нескольких | `Tabs`, `Segmented` | `tabs.tsx` |
| Переключатель, флажок | `Switch`, `Checkbox` | `toggle.tsx` |
| Дата и период | `DatePicker`, `DateRangePicker`, `Calendar` | `date.tsx` |
| Уведомления | `toast`, `notifyError`, `Toaster` | `toast.tsx` |
| Загрузка, пусто, ошибка | `Skeleton`, `SkeletonRows`, `SkeletonCards`, `Spinner`, `EmptyState`, `ErrorNote` | `states.tsx` |
| Таблица с закреплённой шапкой | `DataTable` | `table.tsx` |
| Подгрузка по мере прокрутки | `useInfinite` | `infinite.tsx` |
| Палитра команд | `CommandPalette` | `command.tsx` |
| Разметка страницы | `Page`, `Section`, `Card`, `Row`, `List`, `ListItem`, `Pill`, `Meter`, `Kbd` | `layout.tsx` |
| Анимации | `Stagger`, `StaggerItem`, `Reveal`, `HoverCard`, `Counter`, `PageTransition`, `useKept`, `useHotkey` | `motion.tsx` |
| Формы с проверкой | `useZodForm`, `rules`, `z`, `Controller`, `toNumber` | `form.ts` |

## Кнопки

```tsx
<Button onClick={save}>Сохранить</Button>
<Button variant="outline">Отмена</Button>
<Button variant="danger" busy={deleting}>Удалить</Button>
<Button variant="ghost" size="icon" aria-label="Обновить"><RefreshCw /></Button>
<CopyButton text={secret} />
```

`variant`: `default`, `brand`, `outline`, `ghost`, `danger`, `danger-outline`. `size`: `sm`, `default`, `lg`, `icon`. `busy` показывает индикатор и блокирует кнопку. По умолчанию `type="button"`; для отправки формы укажите `type="submit"`.

## Поля

```tsx
<Field label="Название" hint="Как ключ будет называться в журнале" error={errors.name?.message}>
  <Input placeholder="Ноутбук Иванова" invalid={!!errors.name} {...form.register("name")} />
</Field>

<SearchInput value={query} onChange={setQuery} placeholder="Поиск по названию" />
<TagInput value={domains} onChange={setDomains} placeholder="corp.example.ru" mono />
```

Если внутри `Field` не поле ввода, а `Select`, `Combobox`, `DatePicker` или группа флажков, добавьте `as="div"` и задайте компоненту `aria-label`.

## Список и список с поиском

```tsx
<Select
  aria-label="Решение"
  value={decision}                       // "" — ничего не выбрано
  onChange={setDecision}
  placeholder="Любое решение"
  options={[
    { value: "", label: "Любое решение" },
    { value: "external", label: "Наружу", dot: "var(--external)" },
    { value: "block", label: "Отклонён", dot: "var(--block)", hint: "секреты" },
  ]}
/>

<Combobox
  aria-label="Ключ"
  value={keyId}
  onChange={setKeyId}
  options={keys.map((k) => ({ value: k.id, label: k.name, hint: k.owner }))}
  placeholder="Все ключи"
  allowCustom                            // разрешить значение, которого нет в списке
/>
```

`Select` годится для короткого перечня, `Combobox` — когда вариантов много и нужен поиск.

## Меню

```tsx
<Menu
  trigger={<Button variant="ghost" size="icon" aria-label="Действия"><MoreHorizontal /></Button>}
  items={[
    { label: "Изменить", icon: <Pencil />, onSelect: edit },
    { separator: true },
    { label: "Удалить", icon: <Trash2 />, danger: true, onSelect: remove },
  ]}
/>
```

## Окна

```tsx
<Dialog open={open} onOpenChange={setOpen} title="Новый бюджет" description="Действует сразу">
  …
  <DialogFooter>
    <Button variant="outline" onClick={() => setOpen(false)}>Отмена</Button>
    <Button type="submit">Добавить</Button>
  </DialogFooter>
</Dialog>

<ConfirmDialog
  open={!!revoking}
  onOpenChange={(v) => !v && setRevoking(null)}
  title="Отозвать ключ?"
  body="Отменить отзыв нельзя."
  confirm="Отозвать"
  typeToConfirm={revoking?.name}         // кнопка станет доступна после ввода названия
  onConfirm={async () => { await api.revokeKey(revoking!.id); }}
/>

<Sheet open={!!row} onOpenChange={(v) => !v && setRow(null)} title="Запрос" side="right">…</Sheet>
```

`ConfirmDialog` сам показывает состояние отправки и ошибку, если `onConfirm` её бросил. Чтобы содержимое не пропадало во время закрытия окна, которое открыто «пока значение задано», оберните значение в `useKept`:

```tsx
const shown = useKept(revoking);         // помнит последнее непустое значение
```

## Подсказка и всплывающее окно

```tsx
<Tooltip content="Модель не отвечает и временно отключена">
  <span tabIndex={0}><Pill tone="red">Не отвечает</Pill></span>
</Tooltip>

<Popover trigger={<Button variant="outline">Фильтры</Button>} className="w-72 p-3">…</Popover>
```

Подсказка появляется при наведении и при фокусе с клавиатуры, поэтому элемент внутри должен принимать фокус.

## Вкладки, переключатель, флажок

```tsx
<Tabs value={tab} onChange={setTab} items={[
  { value: "day", label: "По дням", content: <ByDay /> },
  { value: "model", label: "По моделям", content: <ByModel /> },
]} />

<Segmented label="Период" value={days} onChange={setDays} items={[
  { value: "7", label: "7 дней" }, { value: "30", label: "30 дней" },
]} />

<Switch checked={on} onChange={setOn} label="Отключить модель" hint="Запросы пойдут по резервной цепочке" />
<Checkbox checked={agree} onChange={setAgree} label="Только отклонённые" />
```

## Дата и период

```tsx
<DatePicker value={expires} onChange={setExpires} min={toISODate(new Date())} placeholder="Бессрочно" />

<DateRangePicker
  value={{ from: "2025-05-01", to: "2025-05-31" }}
  onChange={setRange}                    // { from: "ГГГГ-ММ-ДД", to: "ГГГГ-ММ-ДД" }
  max={toISODate(new Date())}
/>
```

В `DateRangePicker` есть готовые периоды: сегодня, 7, 30 и 90 дней.

## Уведомления

`<Toaster />` уже подключён в `main.tsx`. В любом месте:

```tsx
toast.success("Ключ отозван");
toast.error("Не удалось сохранить");
notifyError(err);                        // показывает текст ошибки
```

## Загрузка, пустое состояние, ошибка

```tsx
{!data ? <SkeletonRows rows={6} /> : data.length === 0 ? (
  <EmptyState icon={<ScrollText />} title="Записей нет" hint="Журнал заполнится, когда пойдут запросы." action={<Button>Выпустить ключ</Button>} />
) : …}
<ErrorNote>{error}</ErrorNote>           // пустая строка — ничего не рисует
```

## Таблица и подгрузка по мере прокрутки

```tsx
const { visible, sentinel } = useInfinite(rows, 50, loadMore);  // loadMore — подгрузка следующей страницы с сервера, необязательна

<DataTable
  rows={visible}
  rowKey={(r) => r.id}
  loading={!rows}
  maxHeight="calc(100dvh - 240px)"       // шапка закреплена, прокручивается тело
  onRowClick={setRow}
  columns={[
    { key: "time", header: "Время", cell: (r) => fmtDateTime(r.time) },
    { key: "model", header: "Модель", cell: (r) => r.model },
    { key: "cost", header: "Стоимость", align: "right", cell: (r) => rub(r.cost) },
  ]}
  empty={<EmptyState icon={<SearchX />} title="Ничего не найдено" />}
  footer={sentinel ?? undefined}
/>
```

`useInfinite` показывает список частями и добавляет следующую часть, когда пользователь докручивает до «маяка» `sentinel`. Его можно использовать и без таблицы — поставьте `sentinel` после списка.

## Анимации

```tsx
<Stagger className="grid gap-3 sm:grid-cols-2">
  {items.map((i) => (
    <StaggerItem key={i.id}>
      <HoverCard className="p-4">…</HoverCard>   // карточка, приподнимается при наведении
    </StaggerItem>
  ))}
</Stagger>

<Counter value={total} format={rub} className="text-18 font-medium" />   // число досчитывает до значения
<Reveal>…</Reveal>                                // появляется, когда докручено до блока
<List>{rows.map((r) => <ListItem key={r.id}>…</ListItem>)}</List>        // строки с появлением и подсветкой
```

## Формы

```tsx
const schema = z.object({
  name: rules.required("Дайте ключу название"),
  rpm: rules.amount({ integer: true, optional: true }),
  period: z.enum(["day", "month"]),
});

const form = useZodForm(schema, { name: "", rpm: "", period: "month" });
const { errors, isSubmitting } = form.formState;

<form noValidate onSubmit={form.handleSubmit(async (v) => { await api.create({ ...v, rpm: toNumber(v.rpm) }); })}>
  <Field label="Название" error={errors.name?.message}>
    <Input invalid={!!errors.name} {...form.register("name")} />
  </Field>
  <Controller control={form.control} name="period" render={({ field }) => (
    <Field as="div" label="Период">
      <Select aria-label="Период" value={field.value} onChange={field.onChange} options={periods} />
    </Field>
  )} />
  <Button type="submit" busy={isSubmitting}>Сохранить</Button>
</form>
```

Обычные поля подключаются через `form.register`, компоненты выбора — через `Controller`. Готовые правила: `rules.required(текст)`, `rules.login`, `rules.password`, `rules.amount({ min, integer, optional })`.

## Палитра команд

```tsx
useHotkey("k", () => setOpen((v) => !v));        // Ctrl+K или ⌘K

<CommandPalette open={open} onOpenChange={setOpen} groups={[
  { heading: "Разделы", items: [{ id: "nav:/keys", label: "Ключи", icon: <KeyRound />, onSelect: () => navigate("/keys") }] },
]} />
```

## Про старый `components/ui.tsx`

Файл оставлен для страниц «Обзор» и «Журнал». Его `Select` теперь рисует библиотечный список из kit, сохраняя прежний вид вызова (`<option>` внутри, `onChange` с `e.target.value`). В новом коде берите компоненты из kit; когда на kit перейдут оставшиеся страницы, `ui.tsx` можно удалить.

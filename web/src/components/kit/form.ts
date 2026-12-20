import { zodResolver } from "@hookform/resolvers/zod";
import { useForm, type DefaultValues, type FieldValues } from "react-hook-form";
import { z } from "zod";

export { Controller } from "react-hook-form";
export { z };

// useZodForm — форма на react-hook-form с проверкой по схеме zod.
// Поля проверяются при отправке, а после первой ошибки — при каждом изменении.
export function useZodForm<T extends FieldValues>(schema: z.ZodType<T, T>, defaultValues: DefaultValues<T>) {
  return useForm<T>({ resolver: zodResolver(schema), defaultValues, mode: "onSubmit", reValidateMode: "onChange" });
}

// Готовые правила для частых полей. Сообщения — на русском, без технических слов.
export const rules = {
  required: (what = "Заполните поле") => z.string().trim().min(1, what),
  login: z
    .string()
    .trim()
    .min(3, "Не короче 3 знаков")
    .max(64, "Не длиннее 64 знаков")
    .regex(/^[a-zA-Z0-9._-]+$/, "Только латинские буквы, цифры, точка, дефис и подчёркивание"),
  password: z.string().min(10, "Не короче 10 знаков"),
  // Число в текстовом поле: пустая строка допустима, если поле необязательное.
  amount: (opts: { min?: number; integer?: boolean; optional?: boolean } = {}) =>
    z.string().refine((s) => {
      const v = s.trim().replace(",", ".");
      if (v === "") return !!opts.optional;
      const n = Number(v);
      return Number.isFinite(n) && n >= (opts.min ?? 0) && (!opts.integer || Number.isInteger(n));
    }, opts.integer ? "Введите целое число" : "Введите число"),
};

export const toNumber = (s: string) => Number(s.trim().replace(",", ".")) || 0;

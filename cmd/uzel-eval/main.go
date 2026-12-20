// Команда uzel-eval — стенд оценки: строит размеченный набор запросов,
// прогоняет его через контур проверки и записывает отчёт с показателями.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"runtime"
	"strings"
	"time"

	"github.com/miroslavrov/uzel/internal/eval"
)

func main() {
	seed := flag.Int64("seed", 1, "зерно набора")
	n := flag.Int("n", 50, "запросов каждой разновидности")
	out := flag.String("out", "", "файл отчёта в Markdown; по умолчанию отчёт печатается")
	jsonOut := flag.String("json", "", "файл с результатами в JSON")
	dump := flag.String("dump", "", "записать набор запросов в файл JSONL и выйти")
	iterations := flag.Int("iterations", 300, "число повторов в замерах времени")
	detURL := flag.String("detector-url", "", "адрес локальной модели для оценки детектора, например http://localhost:11434/v1")
	detModel := flag.String("detector-model", "", "имя локальной модели")
	detN := flag.Int("detector-n", 50, "текстов каждого рода для детектора")
	detParallel := flag.Int("detector-parallel", 2, "одновременных обращений к модели")
	detTimeout := flag.Duration("detector-timeout", 2*time.Minute, "предел времени одного ответа модели")
	flag.Parse()
	if err := run(*seed, *n, *out, *jsonOut, *dump, *iterations, *detURL, *detModel, *detN, *detParallel, *detTimeout); err != nil {
		fmt.Fprintln(os.Stderr, "ошибка:", err)
		os.Exit(1)
	}
}

func run(seed int64, n int, out, jsonOut, dump string, iterations int, detURL, detModel string, detN, detParallel int, detTimeout time.Duration) error {
	cases := eval.Build(seed, n)
	if dump != "" {
		f, err := os.Create(dump)
		if err != nil {
			return err
		}
		defer f.Close()
		enc := json.NewEncoder(f)
		enc.SetEscapeHTML(false)
		for _, c := range cases {
			if err := enc.Encode(c); err != nil {
				return err
			}
		}
		fmt.Fprintf(os.Stderr, "записано запросов: %d\n", len(cases))
		return nil
	}

	rep := eval.Report{Seed: seed, PerKind: n, Env: eval.Env{
		Date: time.Now().Format("2006-01-02"), Go: runtime.Version(), OS: runtime.GOOS, Arch: runtime.GOARCH, CPU: cpuName(), CPUs: runtime.NumCPU(),
	}}
	step := func(name string) { fmt.Fprintln(os.Stderr, "→", name) }
	var err error
	step(fmt.Sprintf("правила: %d запросов", len(cases)))
	if rep.Rules, err = eval.Rules(cases); err != nil {
		return err
	}
	step("маскирование")
	if rep.Masking, err = eval.Masking(cases); err != nil {
		return err
	}
	step("время проверки")
	if rep.Check, err = eval.CheckLatency([]int{1, 10, 100, 1024}, iterations); err != nil {
		return err
	}
	step("задержка шлюза")
	if rep.Overhead, err = eval.Overhead([]int{1, 10, 100}, iterations); err != nil {
		return err
	}
	if detURL != "" {
		if detModel == "" {
			return fmt.Errorf("для оценки детектора нужен параметр -detector-model")
		}
		docs := eval.Documents(seed, detN)
		step(fmt.Sprintf("детектор: %d текстов, модель %s", len(docs), detModel))
		d := eval.Detector(docs, detURL, detModel, detTimeout, detParallel, func(done, total int) {
			if done%10 == 0 || done == total {
				fmt.Fprintf(os.Stderr, "  %d из %d\n", done, total)
			}
		})
		rep.Detector = &d
	}

	if jsonOut != "" {
		b, _ := json.MarshalIndent(rep, "", "  ")
		if err := os.WriteFile(jsonOut, append(b, '\n'), 0o644); err != nil {
			return err
		}
	}
	md := rep.Markdown()
	if out == "" {
		fmt.Print(md)
		return nil
	}
	return os.WriteFile(out, []byte(md), 0o644)
}

func cpuName() string {
	b, err := os.ReadFile("/proc/cpuinfo")
	if err == nil {
		for _, line := range strings.Split(string(b), "\n") {
			if name, ok := strings.CutPrefix(line, "model name"); ok {
				return strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(name), ":"))
			}
		}
	}
	return "процессор не определён"
}

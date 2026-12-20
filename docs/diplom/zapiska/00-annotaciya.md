# Аннотация

Выпускная квалификационная работа посвящена разработке шлюза «Узел», который устанавливается в контуре организации между инструментами разработки программного обеспечения и языковыми моделями. Шлюз проверяет содержимое каждого запроса до отправки и по результату проверки направляет запрос во внешнюю модель, заменяет чувствительные значения метками, направляет запрос в локальную модель или отклоняет его.

В работе проанализированы угрозы утечки данных через запросы к моделям и существующие решения, спроектированы архитектура, модель данных и ролевая модель, реализованы серверная часть на языке Go и панель управления на React и TypeScript. Шлюз выдаёт виртуальные ключи, ограничивает частоту запросов и расходы, ведёт журнал решений без хранения содержимого запросов, показывает аналитику расходов, задержек и решений, оповещает о превышении порогов, предоставляет сотруднику личный кабинет с заявками и сохраняет работоспособность при отказе отдельных компонентов. Проведены тестирование и оценка на синтетическом наборе запросов, выполнено экономическое обоснование, рассмотрены вопросы безопасности и экологичности работы.

Пояснительная записка содержит {{PAGES}} страниц, {{FIGS}} рисунков, {{TABLES}} таблиц, 28 источников и 3 приложения.

Ключевые слова: языковая модель, шлюз, утечка данных, персональные данные, маскирование, виртуальный ключ, ролевая модель, отказоустойчивость, Go, PostgreSQL.

# Abstract

The graduation thesis is devoted to the development of Uzel, a gateway deployed inside an organization between software development tools and language models. The gateway inspects every request before it is sent and, depending on the result, forwards it to an external model, replaces sensitive values with placeholders, routes it to a local model, or rejects it.

The thesis analyses data leakage threats in requests to language models and existing solutions, presents the architecture, data model and role model, and describes the implementation of the server side in Go and the administration panel in React and TypeScript. The gateway issues virtual keys, limits request rate and spending, keeps a decision log without storing request content, provides analytics of spending, latency and decisions, raises alerts when thresholds are exceeded, offers employees a self-service account with access requests, and remains operational when individual components fail. Testing and evaluation on a synthetic request set, an economic justification, and occupational safety and environmental issues are covered.

The explanatory note contains {{PAGES}} pages, {{FIGS}} figures, {{TABLES}} tables, 28 references and 3 appendices.

Keywords: language model, gateway, data leakage, personal data, masking, virtual key, role-based access control, fault tolerance, Go, PostgreSQL.

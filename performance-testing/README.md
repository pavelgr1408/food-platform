# Нагрузочные испытания Food Platform

Испытания выполняются только для Compose-проекта `food-platform-observe`, loopback 3080/3081, мониторинг 3030/9190, PSP inspection 9191. Docker context desktop-linux; Node.js 22, Python 3.9+, Docker CLI. Данные не удаляются, никакие лимиты не повышаются. Используется стандартный Node fetch и открытый планировщик.

## Запуск

```sh
cd /Users/pavel/food-platform
export PERF_ACTORS_FILE=/private/tmp/fp-performance-actors-20261219.json
export PERF_STAFF_PHONE=+79993333333
# Введите публичный dev-пароль из services/auth/README.md без сохранения в отчёте.
read -s PERF_STAFF_PASSWORD
export PERF_STAFF_PASSWORD
export NO_PROXY=127.0.0.1,localhost no_proxy=127.0.0.1,localhost
python3 -B performance-testing/scripts/idle.py performance-testing/results/idle-$(date -u +%Y%m%dT%H%M%SZ)
python3 -B performance-testing/scripts/run.py smoke smoke 1 120
python3 -B performance-testing/scripts/run.py baseline mixed 1 300
python3 -B performance-testing/scripts/run.py baseline2 mixed 2 300
python3 -B performance-testing/scripts/run.py ramp5 mixed 5 300
```

Уточнение, stress, spike, soak, closed, сравнение профилей и повторы — `run.py NAME PROFILE RATE SECONDS [--model closed]`. Профили `mixed`, `read`, `write`, `smoke` (в smoke повторяются все write; mixed повторяет каждую 20-ю write-итерацию). Следующая ступень только после оценки summary и сверки. План `test-plan.md`.

Контролируемый отказ, при наличии разрешения: `python3 -B performance-testing/scripts/run.py resilience-menu mixed 2 960 --fault menu --fault-seconds 30`. Допустимы `mock-externals`, `menu`, `notification`. Один фактор. После снятия воздействия проверять backlog, статусы и возврат SLO. Прервать подачу можно созданием файла `STOP` внутри каталога текущего прогона. Аварийное восстановление при остановке runner — `docker unpause food-platform-observe-menu-1` (имя реально затронутого контейнера). `run.py` также выполняет unpause в finally. Не удалять постоянные volumes.

Сбор и пересчет результатов:

```sh
python3 -B performance-testing/scripts/collect.py performance-testing/results/ИМЯ_ПРОГОНА
python3 -B performance-testing/scripts/reconcile.py performance-testing/results/ИМЯ_ПРОГОНА
python3 -B performance-testing/scripts/summary.py performance-testing/results/ИМЯ_ПРОГОНА
```

Папки результатов создаются уникальными; credential file исключен из каталога, не коммитится. Для повторного прогона используйте тот же credential file, если он еще существует. Новая регистрация использует синтетические номера. Данные заказов сохраняются для последующей сверки, безопасный API удаления обработанных заказов отсутствует.

Дополнительные отчеты и графики:

```sh
python3 -B performance-testing/scripts/report.py
python3 -B performance-testing/scripts/timeline.py performance-testing/results/refine-23-20261219T164632Z
python3 -B performance-testing/scripts/memory-history.py
python3 -B performance-testing/scripts/gateway-logs.py performance-testing/results/transition-40-20261219T164319Z
PERF_GRAFANA_ONLY=1 performance-testing/scripts/screenshots.sh performance-testing/results/transition-40-20261219T164319Z
```

`scripts/suite.py` реализует последовательную адаптивную матрицу. Запускать после успешных baseline и проверки ресурсного запаса. Допустимо передать `PERF_RESUME_BRACKET=20,40` для уточнения известного интервала. При safety stop дальнейшее повышение потока прекращается. **В текущем состоянии возобновление матрицы небезопасно:** повторная попытка при 1 итерации/с остановлена по памяти mock-externals. Подтвержденное ограничение и результаты см. [report.md](report.md).

В исходном запуске попытка использовать стандартный matplotlib завершилась отказом proxy 403. Графики созданы из исходных JSON/CSV средствами Python standard library (SVG). Прогноз проверяется `shasum -a 256 -c performance-testing/forecast.sha256` из корня репозитория. Снимки браузера выполняются через локальный образ Playwright в подтвержденной сети стенда. Для PSP использованы минимальные отфильтрованные JSON-срезы и DB reconciliation, повторное чтение общего PSP inspector ради снимка после ресурсного стопа не выполнялось.

### Публикация результатов

Из публичной копии исторических `attempts.jsonl` и `payment-attempts.jsonl` удалены значения ключей идемпотентности. Идентификаторы корзин, заказов, платежей, номера итераций и все измеренные показатели сохранены. Первичные локальные файлы содержат исходные ключи для воспроизведения recovery только на исходном стенде. Дайджесты образов сохранены в `containers.txt` с явной подписью поля.

Выгрузки Prometheus в GitHub упакованы по прогонам в `prometheus.tar.gz` и, при наличии, `prometheus-recovery.tar.gz` без потери данных. Перед пересчетом графиков из метрик распакуйте архивы в исходные каталоги прогона:

```sh
find performance-testing/results -name 'prometheus*.tar.gz' -exec sh -c 'for f do tar -xzf "$f" -C "$(dirname "$f")"; done' sh {} +
```

Сводные таблицы, графики, результаты сверки, журналы генератора и скриншоты доступны непосредственно в репозитории. Публикация компактных архивов также сохраняет работоспособность проверки шаблона Go-сервиса, которая копирует отслеживаемые файлы посредством `xargs` и `tar`.

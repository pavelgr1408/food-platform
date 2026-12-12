workspace "Food Platform · AS-IS" "C4 по текущему коду Food Platform («Лоток») и локальным стендам Docker Compose и Kubernetes." {
    !impliedRelationships false

    model {
        guest = person "Гость" "Ищет ресторан, оформляет заказ и восстанавливает доступ к нему по коду."
        buyer = person "Покупатель" "Заказывает еду, оплачивает и отслеживает заказ."
        staff = person "Сотрудник ресторана" "Работает с очередью, выдачей, кассой и заказами по факсу (STAFF)."
        manager = person "Владелец франшизы / HQ" "Работает с ресторанами и управляет акциями (FRANCHISE_OWNER, HQ_STAFF)."
        operator = person "Оператор стенда" "Наблюдает за работой сервисов и интеграций через метрики."

        maps = softwareSystem "Яндекс Карты" "Tiles API, логотип и переход к построению маршрута из браузера." "External"
        images = softwareSystem "Фотографии каталога" "Внешние источники imageUrl. Хосты CSP по умолчанию: picsum.photos и fastly.picsum.photos." "External"
        fonts = softwareSystem "Google Fonts" "CSS шрифтов и файлы шрифтов для веб-клиентов." "External"

        simulators = softwareSystem "Стенд внешних интеграций" "Локальные реализации контрактов производства, эквайринга, POS, курьерской системы и APNs / FCM / HMS." "External" {
            mocks = container "mock-externals" "Один Go-процесс с отдельными HTTP-listener для модулей. Производственный обмен заказами идёт по Kafka." "Go, net/http, franz-go" "External" {
                mockHost = component "Загрузчик модулей" "main.go и mock/mock.go. Собирает включённые MOCKS модули, запускает их listener и управляет фоновыми эффектами." "Go, net/http"
                mockPing = component "Ping" "mock/ping.go. Проверочный HTTP listener :9090." "Go"
                mockPsp = component "Эквайринг" "mock/payment.go. Listener :9091, инициализация, статус, возврат, страница /pay/{id} и подписанный callback." "Go, HTTP/JSON"
                mockPos = component "Кассовая система" "mock/payment.go. Профиль POS на :9093, операции на кассе, фискальные данные и подписанный callback." "Go, HTTP/JSON"
                mockCourier = component "Курьерская система" "mock/courier.go. Listener :9094, назначение, статусы, координаты, отмена и оплата у курьера." "Go, HTTP/JSON"
                mockProd = component "Производство" "mock/production.go. Kafka-обработка заказов, симуляция приготовления и расчёт lead time. Listener :9092 обслуживает служебные ручки." "Go, franz-go, HTTP/JSON"
                mockProdStore = component "Хранилище симуляции производства" "mock/production_store.go. Состояние в памяти и снимок JSON при заданном MOCK_PRODUCTION_STATE_FILE." "Go, JSON"
                mockPush = component "Push-провайдеры" "mock/push.go. Общий listener :9095 принимает запросы APNs, FCM и HMS по разным путям." "Go, HTTP/JSON"
            }
        }

        platform = softwareSystem "Food Platform" "Заказ еды с самовывозом или доставкой, учёт оплат, рабочее место персонала и управление акциями." {
            customer = container "web-app · SPA покупателя" "Приложение гостя и покупателя выполняется в браузере." "React 19, TypeScript, React Router, TanStack Query, Tailwind CSS, Vite" "Browser" {
                customerShell = component "Маршрутизация и оболочка" "src/main.tsx, src/app/App.tsx и components/Layout.tsx. Провайдеры приложения, маршруты и навигация." "React Router, TanStack Query, @fp/ui"
                customerCatalog = component "Поиск ресторана и меню" "pages/Home.tsx и Restaurant.tsx. Геолокация браузера, рестораны, меню, модификаторы и локальные фото демо-каталога." "React, Geolocation API"
                customerPromos = component "Витрина акций" "pages/Promotions.tsx и components/PromotionCatalog.tsx. Национальные акции и акции выбранного ресторана." "React, TanStack Query"
                customerMap = component "Выбор на карте" "components/MapPicker.tsx и @fp/ui. Отображает подложку при настроенном ключе Tiles API, метки и точку пользователя." "Leaflet, Яндекс Tiles API"
                customerCart = component "Корзина и оформление" "pages/Cart.tsx и lib/cart.ts. Позиции, скидки, способ получения, предварительная оценка приготовления самовывоза и оформление." "React, TanStack Query"
                customerOrders = component "Заказы и отслеживание" "pages/Order.tsx и Orders.tsx. История, статусы, ETA, оплата, курьер и действия с заказом. В Compose режим poll отслеживает результат через API Food Platform." "React, TanStack Query"
                customerGuest = component "Восстановление заказа" "components/GuestOrderRecovery.tsx, pages/Order.tsx и lib/local.ts. Код восстановления и список гостевых заказов в браузере." "React, localStorage, cookie"
                customerSession = component "Вход и профиль" "pages/AuthPages.tsx, Profile.tsx, app/auth.tsx и @fp/api/session. Регистрация, вход, профиль и обновление сессии." "React, Web Storage, @fp/api"
                customerApi = component "Клиент API" "@fp/api. Сгенерированные типы OpenAPI, fetch, problem+json, обновление токена, cookie и Idempotency-Key." "TypeScript, Fetch API"
                customerMock = component "Браузерный режим mock" "@fp/mocks, src/mocks и pages/MockGateway.tsx. Перехват HTTP, тестовые данные и экран имитации оплаты." "MSW, localStorage"
            }

            staffApp = container "web-app-staff · SPA персонала" "Очередь и выдача заказов, касса, факс-заказы и управление акциями." "React 19, TypeScript, React Router, TanStack Query, Tailwind CSS, Vite" "Browser" {
                staffShell = component "Маршрутизация и рабочая оболочка" "src/main.tsx, app/App.tsx, components/Shell.tsx. Провайдеры, guards и навигация." "React Router, TanStack Query, @fp/ui"
                staffSession = component "Сессия сотрудника" "app/auth.tsx и pages/Login.tsx. Вход, выход, проверка ролей и доступных ресторанов." "React, @fp/api/session"
                staffWorkplace = component "Рабочий ресторан" "app/workplace.tsx и lib/local.ts. Список привязанных ресторанов и сохранение выбранного рабочего места." "React, localStorage"
                staffOrders = component "Очередь и карточка заказа" "pages/Queue.tsx и OrderPage.tsx. Список, просмотр заказа, выдача, отмена, POS-оплата." "React, TanStack Query"
                staffFax = component "Факс-заказ" "pages/Fax.tsx и lib/faxCart.ts. Меню и оформление заказа сотрудником." "React, TanStack Query"
                staffPromo = component "Акции" "pages/Promotions.tsx, PromotionEditor.tsx и lib/promo.ts. Список, редактирование, история, активация и завершение." "React, TanStack Query"
                staffApi = component "Клиент API" "@fp/api. Запросы к gateway, обработка ошибок, обновление токена и идемпотентность." "TypeScript, Fetch API"
                staffMock = component "Браузерный режим mock" "@fp/mocks. MSW перехватывает вызовы, включая очереди, кассу и операции с акциями." "MSW, localStorage"
            }

            customerHost = container "web-app · Nginx" "Раздаёт dist клиентского приложения и проксирует /api/* на gateway." "nginx-unprivileged 1.27 Alpine" {
                customerStatic = component "Раздача SPA" "frontend/nginx.conf.template. Статика, cache headers, CSP и fallback на index.html для маршрутов SPA." "Nginx"
                customerProxy = component "Прокси API" "frontend/nginx.conf.template. Убирает /api/, передаёт forwarded-заголовки и отправляет запрос на gateway:8080." "Nginx, HTTP/1.1"
            }
            staffHost = container "web-app-staff · Nginx" "Тот же Dockerfile и шаблон Nginx, отдельная сборка APP=web-app-staff." "nginx-unprivileged 1.27 Alpine" {
                staffStatic = component "Раздача SPA персонала" "frontend/nginx.conf.template. Статика, cache headers, CSP и fallback на index.html." "Nginx"
                staffProxy = component "Прокси API персонала" "frontend/nginx.conf.template. Переадресует /api/* на gateway:8080 со снятием префикса." "Nginx, HTTP/1.1"
            }

            gateway = container "gateway" "HTTP-периметр. CORS, лимиты, проверки доступа и проксирование публичного API." "Go 1.24, net/http" {
                gwPerimeter = component "HTTP-периметр и reverse proxy" "internal/gateway. Обрабатывает CORS, размер тела и таймаут, очищает входные identity-заголовки и отправляет запрос upstream." "Go, net/http"
                gwRoutes = component "Таблица публичных маршрутов" "internal/routes/routes.json. Метод, path pattern, upstream, режим доступа, роли и sensitive." "Go, JSON"
                gwIp = component "Определение IP клиента" "internal/clientip. Учитывает доверенные CIDR и цепочку прокси." "Go, net/netip"
                gwRate = component "Ограничитель запросов" "internal/limiter. Token bucket в памяти процесса, общий и отдельный лимит для auth." "Go"
                gwJwt = component "Проверка JWT" "pkg/authclient. Кэш JWKS, проверка подписи, issuer и audience." "Go, JWT, JWKS"
                gwIntrospect = component "Клиент introspection" "internal/introspect. Дополнительная проверка sensitive-маршрутов, кэш результатов." "Go, HTTP/JSON"
                gwMetrics = component "Метрики gateway" "cmd/gateway-service. Отдельный HTTP listener :9100 для GET /metrics. Health и readiness на :8080." "Prometheus"
            }

            auth = container "auth" "Учетные записи, сессии, роли, привязки к ресторанам, JWT/JWKS и решения авторизации." "Go 1.24, net/http, pgx" {
                authHttp = component "HTTP API auth" "internal/httpapi. Register, login, refresh, logout, me, introspect, authorize и JWKS." "Go, net/http"
                authService = component "Учетные записи и сессии" "internal/service. Проверка bcrypt-паролей, ротация refresh-токенов, получение ролей и отзыв сессии." "Go, bcrypt"
                authPolicy = component "Политика авторизации" "internal/domain/authorize.go. Решение по ролям, привязкам к ресторанам и типу запрошенного действия." "Go"
                authJwt = component "Подпись JWT и публикация JWKS" "internal/token. RSA-ключи из файлов, RS256 access-токены и открытые ключи." "Go, JWT, RSA/RS256"
                authStore = component "Репозиторий auth" "internal/store. Пользователи, роли, устройства, привязки к ресторанам и refresh-токены." "Go, pgx"
            }

            restaurant = container "restaurant" "Каталог ресторанов, геопоиск, расписания и доступность." "Go 1.24, net/http, pgx" {
                restHttp = component "HTTP API ресторанов" "internal/httpapi. Поиск и получение ресторана, DTO и обработка ошибок." "Go, net/http"
                restCatalog = component "Поиск и доступность" "internal/service, internal/domain, pkg/restaurantschedule. Формирует фильтры, вычисляет расстояние, режим работы и доступность." "Go"
                restGeo = component "Справочник городов" "internal/geocode. Сопоставляет текст адреса с центроидом города по локальному справочнику." "Go"
                restStore = component "Репозиторий ресторанов" "internal/store. Рестораны, поля доставки, рабочие часы и исключения." "Go, pgx"
                restJwt = component "Аутентификация запросов" "pkg/authclient. Локальная проверка токена по JWKS в полном Compose." "Go, JWT, JWKS"
            }

            menu = container "menu" "Меню, цены, модификаторы, доступность позиций и перепроверка корзины." "Go 1.24, net/http, pgx" {
                menuHttp = component "HTTP API меню" "internal/httpapi. Выдача меню и POST /restaurants/{restaurantId}/menu/validation." "Go, net/http"
                menuCatalog = component "Каталог и валидация" "internal/service и internal/domain. Проверяет позиции, стоп-лист, ограничения модификаторов, актуальные цены и сумму." "Go"
                menuStore = component "Репозиторий меню" "internal/store. Меню, категории, позиции и модификаторы из PostgreSQL." "Go, pgx"
                menuJwt = component "Аутентификация запросов" "pkg/authclient. Проверяет JWT в режиме JWKS." "Go, JWT, JWKS"
            }

            orders = container "orders" "Корзина, оформление, состояние заказа, очередь персонала, скидки и ETA." "Go 1.24, net/http, pgx, franz-go" {
                ordHttp = component "HTTP API заказов и корзин" "internal/httpapi. Публичные и staff-операции, DTO и внутренний endpoint проверки гостевого доступа." "Go, net/http"
                ordJwt = component "Аутентификация запросов" "pkg/authclient. Проверяет JWT в режиме JWKS." "Go, JWT, JWKS"
                ordCart = component "Корзина и оформление" "internal/service/cart.go, cart_eta.go и order.go. Перепроверка состава, расчёт скидок, ETA самовывоза и создание заказа." "Go"
                ordLife = component "Жизненный цикл и рабочая очередь" "internal/service, internal/domain. Переходы, выдача, отмена, факс-заказы, очередь, ETA, смена способа получения." "Go"
                ordGuest = component "Доступ гостя" "internal/service/guest_access.go и pkg/guestaccess. Код восстановления, cookie, хеши и проверка права на конкретный заказ." "Go, HTTP cookie"
                ordClients = component "Клиенты menu и restaurant" "internal/clients. Проверка меню и получение расписания, зоны и параметров ресторана." "Go, HTTP/JSON"
                ordStore = component "Репозиторий заказов" "internal/store. Корзины, заказы, позиции, история, счётчики, гостевые grants и реплики акций и lead time." "Go, pgx"
                ordConsumer = component "Обработчики входящих событий" "Четыре consumer group. Оплата, позиции производства и lead time, доставка, компактная реплика акций. Inbox, ретраи и DLQ через pkg/kafka." "Go, franz-go"
                ordOutbox = component "Outbox relay" "Считывает transactional outbox и публикует orders.state и orders.status." "Go, pgx, franz-go"
                ordJanitor = component "Таймеры заказа" "internal/service/janitor.go. Обрабатывает истечение ожидания оплаты и самовывоз, за которым не пришли." "Go"
                ordIdem = component "Хранилище идемпотентности HTTP" "pkg/idempotency. Защита повторяемых мутаций и очистка устаревших записей." "Go, pgx"
            }

            payment = container "payment" "Онлайн-оплата, оплата у курьера и на кассе, вебхуки, сверка и возвраты." "Go 1.24, net/http, pgx, franz-go" {
                payHttp = component "HTTP API и вебхуки оплат" "internal/httpapi. Методы оплаты, инициализация, POS, чтение состояния и проверка подписи webhook." "Go, net/http, HMAC"
                payJwt = component "Аутентификация запросов" "pkg/authclient. Проверяет JWT в режиме JWKS." "Go, JWT, JWKS"
                payService = component "Оплата и переходы состояния" "internal/service и internal/returnurl. Проверяет заказ и returnUrl, создаёт операции и применяет результат платёжной системы." "Go"
                payUpstream = component "Адаптеры эквайринга и POS" "internal/gateway. Запрашивает инициализацию, состояние и возврат по HTTP. Отдельные настройки для эквайринга и POS." "Go, HTTP/JSON"
                payGuest = component "Проверка доступа гостя" "pkg/guestaccess. Проверяет cookie гостевого заказа через orders." "Go, HTTP/JSON"
                payStore = component "Репозиторий оплат" "internal/store. Операции, входящие вебхуки, возвраты и реплика заказа/статуса." "Go, pgx"
                payConsumer = component "Обработчик событий заказа" "internal/service/consumer.go. Читает orders.state и orders.status, обновляет локальные данные, обрабатывает отмены." "Go, franz-go"
                payWorkers = component "Сверка и возвраты" "internal/service/reconcile.go и refund.go. Повторно запрашивает неизвестный результат, отправляет и повторяет возвраты." "Go"
                payOutbox = component "Outbox relay" "Публикует orders.payments.status и ссылку для оплаты курьеру orders.payments.link." "Go, pgx, franz-go"
                payIdem = component "Хранилище идемпотентности HTTP" "pkg/idempotency. Сохраняет результаты повторяемых операций оплаты." "Go, pgx"
            }

            loyalty = container "loyalty" "Публичный список акций, управление, история, правила и публикация изменений." "Go 1.24, net/http, pgx, franz-go" {
                loyHttp = component "HTTP API акций" "internal/httpapi. Публичный список и управление всем жизненным циклом акции." "Go, net/http"
                loyJwt = component "Аутентификация запросов" "pkg/authclient. Проверяет JWT в режиме JWKS." "Go, JWT, JWKS"
                loyService = component "Жизненный цикл акций" "internal/service и internal/domain. Правила скидок, область действия, активация, завершение и история." "Go"
                loyPolicy = component "Проверка полномочий" "internal/authz. В режиме JWKS обращается к auth за решением promotion.manage." "Go, HTTP/JSON"
                loyStore = component "Репозиторий акций" "internal/store. Акции и история изменений." "Go, pgx"
                loyOutbox = component "Outbox relay" "Публикует promotions.discount из outbox. Orders использует топик для своей реплики акций." "Go, pgx, franz-go"
                loyIdem = component "Хранилище идемпотентности HTTP" "pkg/idempotency. Сохраняет результаты повторяемых операций управления акциями." "Go, pgx"
            }

            delivery = container "delivery" "Заявки на доставку, курьерские статусы и координаты." "Go 1.24, net/http, pgx, franz-go, Redis" {
                delHttp = component "HTTP API доставки и callback" "internal/httpapi. Выдаёт статус и координаты с контролем доступа, принимает подписанные курьерские вебхуки." "Go, net/http, HMAC"
                delJwt = component "Аутентификация запросов" "pkg/authclient. Проверяет JWT в режиме JWKS." "Go, JWT, JWKS"
                delService = component "Заявка на доставку" "internal/service и internal/domain. Управляет заявкой, применяет статусы и связывает доставку со ссылкой оплаты." "Go"
                delCourier = component "Клиент курьерской системы" "internal/courier. Создание, отмена, статус и координаты по HTTP." "Go, HTTP/JSON"
                delRestaurant = component "Клиент restaurant" "internal/restaurant. Читает координаты и сведения точки забора." "Go, HTTP/JSON"
                delGuest = component "Проверка доступа гостя" "pkg/guestaccess. Проверяет гостевой доступ к заказу через orders." "Go, HTTP/JSON"
                delLocation = component "Кэш координат" "internal/location. Redis с TTL. Для срезов без REDIS_ADDR предусмотрена память процесса." "Go, Redis"
                delStore = component "Репозиторий доставки" "internal/store. Заявки, история, входящие вебхуки, ссылки оплаты и отменённые заказы." "Go, pgx"
                delConsumer = component "Обработчик заказов и ссылок" "internal/service/consumer.go. Подписан на orders.state, orders.status и orders.payments.link." "Go, franz-go"
                delWorker = component "Сверка и опрос курьера" "internal/service/reconcile.go. Сверяет статус, обновляет координаты, учитывает дедлайн поиска." "Go"
                delOutbox = component "Outbox relay" "Публикует orders.delivery.status из transactional outbox." "Go, pgx, franz-go"
            }

            notification = container "notification" "Регистрация токенов устройств и отправка push по событиям заказа." "Go 1.24, net/http, pgx, franz-go" {
                notHttp = component "HTTP API токенов устройств" "internal/httpapi. Регистрация, список и удаление токенов с контролем доступа." "Go, net/http"
                notJwt = component "Аутентификация запросов" "pkg/authclient. Проверяет JWT в режиме JWKS." "Go, JWT, JWKS"
                notService = component "Управление токенами" "internal/service/service.go. Поддерживает токены платформ и связь с пользователем." "Go"
                notConsumer = component "Обработчик статуса заказа" "internal/service/consumer.go. Преобразует подходящие переходы orders.status в задания на уведомления." "Go, franz-go"
                notSender = component "Диспетчер уведомлений" "internal/service/dispatcher.go. Забирает задания, отправляет, планирует повторы и учитывает неактуальные токены." "Go"
                notPush = component "Маршрутизатор push HTTP" "internal/push. Выбирает протокол APNs, FCM или HMS и интерпретирует ответ." "Go, HTTP/JSON"
                notStore = component "Репозиторий уведомлений" "internal/store. Токены и очередь уведомлений с состоянием попыток." "Go, pgx"
            }

            postgres = container "PostgreSQL" "Один сервер PostgreSQL на локальном стенде. У каждого из восьми сервисов своя БД и роль. Миграции принадлежат сервисам." "PostgreSQL 17 Alpine" "Database" {
                pgAuth = component "База auth" "Пользователи, роли, привязки, устройства и refresh-токены." "PostgreSQL"
                pgRestaurant = component "База restaurant" "Рестораны, часы работы и исключения." "PostgreSQL"
                pgMenu = component "База menu" "Меню, категории, блюда и модификаторы." "PostgreSQL"
                pgOrders = component "База orders" "Корзины, заказы, история, гостевой доступ, реплики, outbox, inbox и idempotency." "PostgreSQL"
                pgPayment = component "База payment" "Операции, вебхуки, возвраты, реплики заказа/статуса, outbox, inbox и idempotency." "PostgreSQL"
                pgLoyalty = component "База loyalty" "Акции, история, outbox и idempotency." "PostgreSQL"
                pgDelivery = component "База delivery" "Заявки и история, вебхуки, ссылки на оплату, отменённые заказы, outbox и inbox." "PostgreSQL"
                pgNotification = component "База notification" "Токены устройств, задания на отправку и inbox." "PostgreSQL"
            }

            kafka = container "Kafka" "Один брокер и контроллер KRaft. Восемь прикладных топиков, DLQ для каждого. Автосоздание топиков отключено." "Apache Kafka 3.9.0, KRaft" "Broker" {
                kBroker = component "Брокер Kafka" "INTERNAL :9092 и EXTERNAL :29092. Хранит журналы топиков и смещения групп потребителей." "Kafka Broker"
                kController = component "Контроллер KRaft" "Listener :9093, метаданные кластера. В том же процессе, что и брокер." "KRaft"
                kState = component "orders.state" "Снимок заказа. Издатель orders. Потребители payment, delivery и mock-производство. Три раздела." "Kafka topic"
                kStatus = component "orders.status" "Переход статуса. Издатель orders. Потребители payment, delivery, notification и mock-производство. Три раздела." "Kafka topic"
                kDish = component "orders.dish.status" "Статус позиции заказа. Издатель mock-производство, потребитель orders. Три раздела." "Kafka topic"
                kLead = component "production.lead.time" "Время приготовления ресторана. Издатель mock-производство, потребитель orders. Один раздел." "Kafka topic"
                kPayStatus = component "orders.payments.status" "Результат оплаты. Издатель payment, потребитель orders. Три раздела." "Kafka topic"
                kPayLink = component "orders.payments.link" "Ссылка на оплату у курьера. Издатель payment, потребитель delivery. Три раздела." "Kafka topic"
                kDelivery = component "orders.delivery.status" "Статус доставки. Издатель delivery, потребитель orders. Три раздела." "Kafka topic"
                kPromo = component "promotions.discount" "Состояние скидки. Издатель loyalty, потребитель orders. Один раздел, cleanup.policy=compact." "Kafka topic"
                kDlq = component "Топики *.dlq" "По одному разделу и 14 дней хранения на каждый DLQ из topics.txt. Публикация через pkg/kafka после исчерпания ретраев обработки." "Kafka topics"
            }
            kafkaInit = container "kafka-init" "Одноразовый job после готовности брокера: kafka-init в Compose, kafka-topics в Kubernetes." "Bash, kafka-topics.sh" {
                initCatalog = component "Манифест топиков" "deploy/compose/kafka/topics.txt, генерируется из contracts/asyncapi/kafka-events.yaml." "Text, AsyncAPI"
                initJob = component "Создание топиков" "deploy/compose/kafka/create-topics.sh. В Kubernetes скрипт и список передаются через ConfigMap. Читает имена, число разделов и параметры, создаёт топики через kafka-topics.sh." "Bash, Kafka Admin API"
            }

            redis = container "Redis" "Координаты курьеров для delivery. В полном Compose включён профиль redis." "Redis 7 Alpine" "Database" {
                redisLocation = component "Ключи координат курьеров" "delivery:courier-location:<orderId>. JSON-координаты с TTL, операции SET / GET / DEL." "Redis, JSON"
            }

            prometheus = container "Prometheus" "Собирает метрики девяти Go-сервисов в профиле observe-up." "Prometheus 3.13.6" "Observability" {
                promScrape = component "Сбор метрик food-platform" "deploy/compose/monitoring/prometheus.yml. Девять статических целей, интервал 5 секунд, label component по имени сервиса." "Prometheus scrape"
                promAlerts = component "Правила оповещений" "monitoring/alerts.yml. Prometheus вычисляет правила по рядам метрик." "PromQL"
                promStorage = component "Хранилище рядов" "Локальный TSDB на томе prometheus-data. Retention 7 дней и 512 MB." "Prometheus TSDB"
                promQuery = component "HTTP API и UI Prometheus" "Запросы к TSDB на :9090, источник данных для Grafana." "HTTP, PromQL"
            }
            grafana = container "Grafana" "Панели состояния сервисов, заказов и интеграций в профиле observe-up." "Grafana 12.4.16" "Observability" {
                grafUi = component "Интерфейс панелей" "Веб-интерфейс :3000 с анонимной ролью Viewer в локальном профиле." "Grafana"
                grafDash = component "Панели Food Platform" "monitoring/grafana/dashboards. services, service, orders и integrations." "Grafana dashboards"
                grafSource = component "Источник food-prometheus" "Provisioning datasource. Запрашивает Prometheus по http://prometheus:9090 через сервер Grafana." "HTTP, PromQL"
            }
        }

        // L1. Внешние интеграции здесь представлены запущенными реализациями из tools/mock-externals.
        guest -> platform "Ищет ресторан, оформляет и проверяет гостевой заказ" "Веб"
        buyer -> platform "Заказывает, оплачивает и отслеживает заказ" "Веб"
        staff -> platform "Обрабатывает заказы, выдачу, факс и оплату на кассе" "Веб"
        manager -> platform "Управляет акциями и работает с заказами доступных ресторанов" "Веб"
        operator -> platform "Смотрит метрики и панели на стенде observe-up" "Веб"
        platform -> maps "Загружает карты и открывает построение маршрута" "HTTPS"
        platform -> images "Загружает фотографии каталога" "HTTPS"
        platform -> fonts "Загружает веб-шрифты" "HTTPS"
        platform -> simulators "Передаёт заказы в производство, инициирует оплаты, доставки и отправку push" "Kafka, HTTP/JSON"
        simulators -> platform "Возвращает события приготовления, вебхуки оплаты и доставки" "Kafka, HTTP/JSON"

        // L2. Порты HTTP API по окружениям указаны в Deployment. L3 использует порты процессов.
        guest -> customer "Пользуется гостевыми сценариями" "Браузер"
        buyer -> customer "Пользуется каталогом, оплатой и заказами" "Браузер"
        staff -> staffApp "Работает с заказами ресторана" "Браузер"
        manager -> staffApp "Управляет акциями и заказами" "Браузер"
        operator -> grafana "Смотрит панели" "HTTP"
        operator -> prometheus "Смотрит метрики и цели scrape" "HTTP"
        customer -> customerHost "Загружает SPA и обращается к /api/*" "HTTP, same origin" "ComposeWebRoute"
        staffApp -> staffHost "Загружает SPA и обращается к /api/*" "HTTP, same origin" "ComposeWebRoute"
        customer -> maps "Загружает тайлы и логотип, открывает маршрут" "HTTPS :443"
        customer -> images "Загружает фото блюд и ресторанов из imageUrl" "HTTPS :443"
        customer -> fonts "Загружает шрифты" "HTTPS :443"
        staffApp -> fonts "Загружает шрифты" "HTTPS :443"
        customerHost -> gateway "Проксирует /api/* со снятием префикса" "HTTP" "ComposeWebRoute"
        staffHost -> gateway "Проксирует /api/* со снятием префикса" "HTTP" "ComposeWebRoute"
        gateway -> auth "Проксирует /auth/*, загружает JWKS и вызывает /auth/introspect на sensitive-маршрутах" "HTTP"
        gateway -> restaurant "Проксирует каталог ресторанов" "HTTP"
        gateway -> menu "Проксирует меню" "HTTP"
        gateway -> orders "Проксирует корзины, заказы и действия персонала" "HTTP"
        gateway -> payment "Проксирует клиентские и кассовые операции оплаты" "HTTP"
        gateway -> loyalty "Проксирует каталог и управление акциями" "HTTP"
        gateway -> delivery "Проксирует чтение статуса и координат заказа" "HTTP"
        gateway -> notification "Проксирует управление токенами устройств" "HTTP"
        restaurant -> auth "Загружает JWKS" "HTTP"
        menu -> auth "Загружает JWKS" "HTTP"
        orders -> auth "Загружает JWKS" "HTTP"
        payment -> auth "Загружает JWKS" "HTTP"
        loyalty -> auth "Загружает JWKS и запрашивает /auth/authorize для promotion.manage" "HTTP"
        delivery -> auth "Загружает JWKS" "HTTP"
        notification -> auth "Загружает JWKS" "HTTP"
        orders -> menu "Проверяет позиции, модификаторы и цены корзины" "HTTP"
        orders -> restaurant "Читает параметры ресторана для заказа, зоны, графика и ETA" "HTTP"
        delivery -> restaurant "Читает сведения о точке забора" "HTTP"
        payment -> orders "Проверяет cookie через /internal/orders/{orderId}/guest-access" "HTTP"
        delivery -> orders "Проверяет cookie через /internal/orders/{orderId}/guest-access" "HTTP"
        auth -> postgres "Читает и пишет БД auth" "PostgreSQL :5432"
        restaurant -> postgres "Читает и пишет БД restaurant" "PostgreSQL :5432"
        menu -> postgres "Читает и пишет БД menu" "PostgreSQL :5432"
        orders -> postgres "Читает и пишет БД orders" "PostgreSQL :5432"
        payment -> postgres "Читает и пишет БД payment" "PostgreSQL :5432"
        loyalty -> postgres "Читает и пишет БД loyalty" "PostgreSQL :5432"
        delivery -> postgres "Читает и пишет БД delivery" "PostgreSQL :5432"
        notification -> postgres "Читает и пишет БД notification" "PostgreSQL :5432"
        delivery -> redis "Читает и обновляет координаты курьера с TTL" "Redis :6379"
        kafkaInit -> kafka "Создаёт прикладные топики и DLQ" "Kafka Admin API :9092"
        orders -> kafka "Пишет orders.state, orders.status. Читает orders.payments.status, orders.dish.status, production.lead.time, orders.delivery.status, promotions.discount" "Kafka :9092"
        payment -> kafka "Читает orders.state, orders.status. Пишет orders.payments.status, orders.payments.link" "Kafka :9092"
        loyalty -> kafka "Пишет promotions.discount" "Kafka :9092"
        delivery -> kafka "Читает orders.state, orders.status, orders.payments.link. Пишет orders.delivery.status" "Kafka :9092"
        notification -> kafka "Читает orders.status" "Kafka :9092"
        mocks -> kafka "Производство читает orders.state, orders.status и пишет orders.dish.status, production.lead.time" "Kafka :9092"
        payment -> mocks "Инициализирует, сверяет и возвращает платежи через эквайринг и POS" "HTTP :9091 / :9093"
        delivery -> mocks "Создаёт и отменяет заявки, запрашивает статус и координаты" "HTTP :9094"
        notification -> mocks "Отправляет запросы APNs, FCM и HMS" "HTTP :9095"
        mocks -> payment "Отправляет подписанные /webhooks/payments/gateway и /webhooks/payments/pos напрямую в сервис" "HTTP"
        mocks -> delivery "Отправляет подписанный /webhooks/delivery/status напрямую в сервис" "HTTP"
        grafana -> prometheus "Выполняет запросы панелей" "HTTP :9090, PromQL"
        prometheus -> auth "Собирает GET /metrics" "HTTP :8081"
        prometheus -> gateway "Собирает GET /metrics" "HTTP :9100"
        prometheus -> restaurant "Собирает GET /metrics" "HTTP :8082"
        prometheus -> menu "Собирает GET /metrics" "HTTP :8083"
        prometheus -> orders "Собирает GET /metrics" "HTTP :8084"
        prometheus -> payment "Собирает GET /metrics" "HTTP :8085"
        prometheus -> loyalty "Собирает GET /metrics" "HTTP :8086"
        prometheus -> delivery "Собирает GET /metrics" "HTTP :8087"
        prometheus -> notification "Собирает GET /metrics" "HTTP :8088"

        // L3. Зависимости привязаны к компонентам, которые выполняют вызовы или обрабатывают данные.
        customerShell -> customerCatalog "Открывает поиск и меню"
        customerShell -> customerPromos "Открывает витрину /promotions"
        customerCatalog -> customerPromos "Показывает акции ресторана"
        customerPromos -> customerApi "Запрашивает публичный список акций"
        customerShell -> customerCart "Открывает корзину"
        customerShell -> customerOrders "Открывает историю и карточку заказа"
        customerShell -> customerSession "Открывает вход и профиль"
        customerCatalog -> customerMap "Открывает выбор ресторана на карте"
        customerCatalog -> customerApi "Ищет рестораны и получает меню"
        customerCatalog -> images "Загружает фотографии каталога" "HTTPS :443"
        customerCart -> customerMap "Использует выбор точки доставки"
        customerCart -> customerApi "Обновляет корзину и создаёт заказ"
        customerOrders -> customerApi "Запрашивает заказ, ETA, доставку и статус оплаты, выполняет действия"
        customerOrders -> customerGuest "Предлагает восстановить доступ к заказу"
        customerGuest -> customerApi "Обменивает код на гостевой доступ"
        customerSession -> customerApi "Вызывает auth API"
        customerMap -> maps "Получает тайлы и логотип, открывает карту" "HTTPS :443"
        customerApi -> customerProxy "В режиме real отправляет запрос к /api/*" "HTTP, same origin"
        customerApi -> customerMock "В режиме mock вызовы fetch перехватываются через MSW" "Service Worker"
        customer -> customerStatic "Загружает index.html и ресурсы SPA" "HTTP"

        staffShell -> staffSession "Проверяет сессию и роль"
        staffShell -> staffWorkplace "Проверяет доступ к ресторанам"
        staffShell -> staffOrders "Открывает очередь и заказ"
        staffShell -> staffFax "Открывает факс-заказ"
        staffShell -> staffPromo "Открывает управление акциями с guard по роли"
        staffSession -> staffApi "Вызывает auth API"
        staffWorkplace -> staffSession "Читает привязки пользователя"
        staffWorkplace -> staffApi "Получает сведения о ресторанах"
        staffOrders -> staffWorkplace "Использует выбранный ресторан"
        staffOrders -> staffApi "Запрашивает очередь, детали, выдачу, отмену и POS"
        staffFax -> staffWorkplace "Использует выбранный ресторан"
        staffFax -> staffApi "Запрашивает меню и создаёт факс-заказ"
        staffPromo -> staffApi "Вызывает API управления акциями"
        staffApi -> staffProxy "В режиме real отправляет запрос к /api/*" "HTTP, same origin"
        staffApi -> staffMock "В режиме mock вызовы fetch перехватываются через MSW" "Service Worker"
        staffApp -> staffStatic "Загружает index.html и ресурсы SPA" "HTTP"
        customerProxy -> gwPerimeter "Передаёт HTTP-запрос со снятым префиксом" "HTTP :8080"
        staffProxy -> gwPerimeter "Передаёт HTTP-запрос со снятым префиксом" "HTTP :8080"

        gwPerimeter -> gwRoutes "Выбирает обработку по методу и шаблону пути"
        gwPerimeter -> gwIp "Получает IP для лимитера и проксирования"
        gwPerimeter -> gwRate "Применяет token bucket"
        gwPerimeter -> gwJwt "Локально проверяет access JWT"
        gwPerimeter -> gwIntrospect "Проверяет sensitive-запросы дополнительно"
        gwJwt -> authHttp "Загружает /auth/.well-known/jwks.json" "HTTP :8081"
        gwIntrospect -> authHttp "Вызывает /auth/introspect" "HTTP :8081"
        gwPerimeter -> authHttp "Проксирует публичные маршруты /auth" "HTTP :8081"
        gwPerimeter -> restHttp "Проксирует маршруты restaurant" "HTTP :8082"
        gwPerimeter -> menuHttp "Проксирует маршруты menu" "HTTP :8083"
        gwPerimeter -> ordHttp "Проксирует маршруты orders" "HTTP :8084"
        gwPerimeter -> payHttp "Проксирует клиентские и кассовые маршруты payment" "HTTP :8085"
        gwPerimeter -> loyHttp "Проксирует маршруты loyalty" "HTTP :8086"
        gwPerimeter -> delHttp "Проксирует маршруты чтения delivery" "HTTP :8087"
        gwPerimeter -> notHttp "Проксирует маршруты notification" "HTTP :8088"
        promScrape -> gwMetrics "Считывает метрики" "HTTP :9100"

        authHttp -> authService "Выполняет операции учётных записей и сессий"
        authService -> authStore "Читает и меняет учётные записи, роли и сессии"
        authService -> authJwt "Выпускает и проверяет JWT"
        authService -> authPolicy "Передаёт роль, привязки и действие для проверки"
        authStore -> pgAuth "Читает и записывает данные" "PostgreSQL :5432"

        restHttp -> restJwt "Проверяет JWT при наличии"
        restHttp -> restCatalog "Выполняет поиск или получение ресторана"
        restCatalog -> restGeo "Разрешает адрес в центроид"
        restCatalog -> restStore "Получает рестораны, графики и исключения"
        restStore -> pgRestaurant "Читает и записывает данные" "PostgreSQL :5432"
        restJwt -> authHttp "Загружает JWKS" "HTTP :8081"

        menuHttp -> menuJwt "Проверяет JWT при наличии"
        menuHttp -> menuCatalog "Читает меню и валидирует состав"
        menuCatalog -> menuStore "Читает данные меню"
        menuStore -> pgMenu "Читает и записывает данные" "PostgreSQL :5432"
        menuJwt -> authHttp "Загружает JWKS" "HTTP :8081"

        ordHttp -> ordJwt "Проверяет токен в соответствии с режимом доступа маршрута"
        ordHttp -> ordCart "Делегирует операции с корзиной и оформление"
        ordHttp -> ordLife "Делегирует чтение и изменение заказа"
        ordHttp -> ordGuest "Восстанавливает и проверяет гостевой доступ"
        ordHttp -> ordIdem "Оборачивает мутации с Idempotency-Key"
        ordJwt -> authHttp "Загружает JWKS" "HTTP :8081"
        ordCart -> ordClients "Запрашивает актуальные цены и условия ресторана"
        ordLife -> ordClients "Запрашивает условия ресторана и меню для операций заказа"
        ordClients -> menuHttp "Отправляет запрос валидации" "HTTP :8083"
        ordClients -> restHttp "Читает параметры ресторана" "HTTP :8082"
        ordCart -> ordStore "Сохраняет корзину и заказ, читает реплики"
        ordLife -> ordStore "Читает и меняет заказ и историю"
        ordGuest -> ordStore "Сохраняет и проверяет хеши доступа"
        ordConsumer -> ordStore "Записывает результат обработки события и обновляет реплики"
        ordJanitor -> ordStore "Обрабатывает просроченные заказы"
        ordStore -> pgOrders "Сохраняет состояние и записи outbox транзакционно" "PostgreSQL :5432"
        ordIdem -> pgOrders "Читает и пишет записи идемпотентности" "PostgreSQL :5432"
        ordConsumer -> pgOrders "Дедуплицирует через inbox в транзакции обработчика" "PostgreSQL :5432"
        ordOutbox -> pgOrders "Читает и отмечает доставленные записи outbox" "PostgreSQL :5432"
        ordOutbox -> kState "Публикует снимок" "Kafka :9092"
        ordOutbox -> kStatus "Публикует переход статуса" "Kafka :9092"
        ordConsumer -> kPayStatus "Читает результат оплаты" "Kafka :9092"
        ordConsumer -> kDish "Читает статусы позиций" "Kafka :9092"
        ordConsumer -> kLead "Читает lead time" "Kafka :9092"
        ordConsumer -> kDelivery "Читает результат доставки" "Kafka :9092"
        ordConsumer -> kPromo "Читает компактную реплику акций" "Kafka :9092"
        ordConsumer -> kDlq "Записывает сообщения после исчерпания ретраев" "Kafka :9092"

        payHttp -> payJwt "Проверяет токен на API оплат"
        payHttp -> payService "Запускает оплату или передаёт проверенный вебхук"
        payHttp -> payIdem "Оборачивает повторы запросов на оплату"
        payJwt -> authHttp "Загружает JWKS" "HTTP :8081"
        payService -> payGuest "Проверяет доступ гостя к заказу"
        payGuest -> ordHttp "Проверяет гостевую cookie по внутреннему маршруту" "HTTP :8084"
        payService -> payStore "Читает реплику и сохраняет оплату и результат"
        payService -> payUpstream "Инициирует операцию"
        payUpstream -> mockPsp "Инициирует, сверяет и возвращает платёж" "HTTP :9091"
        payUpstream -> mockPos "Инициирует, сверяет и возвращает кассовый платёж" "HTTP :9093"
        payConsumer -> kState "Читает снимок заказа" "Kafka :9092"
        payConsumer -> kStatus "Читает статус заказа" "Kafka :9092"
        payConsumer -> kDlq "Записывает сообщения после исчерпания ретраев" "Kafka :9092"
        payConsumer -> payStore "Обновляет проекции заказов и статус возврата"
        payConsumer -> pgPayment "Дедуплицирует через inbox" "PostgreSQL :5432"
        payWorkers -> payStore "Ищет ожидающие сверки и возвраты, сохраняет результат"
        payWorkers -> payUpstream "Запрашивает статус и выполняет возвраты"
        payStore -> pgPayment "Сохраняет состояние и записи outbox транзакционно" "PostgreSQL :5432"
        payIdem -> pgPayment "Читает и пишет записи идемпотентности" "PostgreSQL :5432"
        payOutbox -> pgPayment "Читает и отмечает доставленные записи outbox" "PostgreSQL :5432"
        payOutbox -> kPayStatus "Публикует результат оплаты" "Kafka :9092"
        payOutbox -> kPayLink "Публикует ссылку для оплаты у курьера" "Kafka :9092"

        loyHttp -> loyJwt "Проверяет токен"
        loyHttp -> loyService "Делегирует чтение и управление акциями"
        loyHttp -> loyIdem "Оборачивает мутации с Idempotency-Key"
        loyJwt -> authHttp "Загружает JWKS" "HTTP :8081"
        loyService -> loyPolicy "Проверяет полномочия для области действия акции"
        loyPolicy -> authHttp "Вызывает POST /auth/authorize" "HTTP :8081"
        loyService -> loyStore "Сохраняет акцию, историю и событие"
        loyStore -> pgLoyalty "Сохраняет состояние и записи outbox транзакционно" "PostgreSQL :5432"
        loyIdem -> pgLoyalty "Читает и пишет записи идемпотентности" "PostgreSQL :5432"
        loyOutbox -> pgLoyalty "Читает и отмечает доставленные записи outbox" "PostgreSQL :5432"
        loyOutbox -> kPromo "Публикует состояние акции" "Kafka :9092"

        delHttp -> delJwt "Проверяет токен на маршрутах чтения"
        delHttp -> delService "Выполняет чтение или передаёт проверенный callback"
        delJwt -> authHttp "Загружает JWKS" "HTTP :8081"
        delService -> delGuest "Проверяет доступ гостевого заказа"
        delGuest -> ordHttp "Проверяет гостевую cookie по внутреннему маршруту" "HTTP :8084"
        delService -> delRestaurant "Получает адрес и координаты забора"
        delRestaurant -> restHttp "Читает сведения о ресторане" "HTTP :8082"
        delService -> delCourier "Создаёт и отменяет заявки"
        delCourier -> mockCourier "Обменивается заявками, статусами и координатами" "HTTP :9094"
        delService -> delStore "Меняет заявку, историю и связанные данные"
        delService -> delLocation "Читает и удаляет координаты"
        delLocation -> redisLocation "Читает и пишет ключи с TTL" "Redis :6379"
        delWorker -> delStore "Находит заявки для сверки"
        delWorker -> delCourier "Запрашивает статус и координаты курьера"
        delWorker -> delLocation "Обновляет координаты"
        delWorker -> delService "Применяет результат сверки"
        delConsumer -> delService "Реагирует на состояние заказа и ссылку оплаты"
        delConsumer -> kState "Читает снимок заказа" "Kafka :9092"
        delConsumer -> kStatus "Читает переход статуса" "Kafka :9092"
        delConsumer -> kPayLink "Читает ссылку оплаты" "Kafka :9092"
        delConsumer -> kDlq "Записывает сообщения после исчерпания ретраев" "Kafka :9092"
        delStore -> pgDelivery "Сохраняет состояние и записи outbox транзакционно" "PostgreSQL :5432"
        delConsumer -> pgDelivery "Дедуплицирует через inbox" "PostgreSQL :5432"
        delOutbox -> pgDelivery "Читает и отмечает доставленные записи outbox" "PostgreSQL :5432"
        delOutbox -> kDelivery "Публикует статус доставки" "Kafka :9092"

        notHttp -> notJwt "Проверяет токен пользователя"
        notHttp -> notService "Регистрирует, перечисляет и удаляет токены"
        notJwt -> authHttp "Загружает JWKS" "HTTP :8081"
        notService -> notStore "Читает и меняет токены"
        notConsumer -> kStatus "Читает переход статуса заказа" "Kafka :9092"
        notConsumer -> kDlq "Записывает сообщения после исчерпания ретраев" "Kafka :9092"
        notConsumer -> notStore "Создаёт задания на отправку для токенов пользователя"
        notConsumer -> pgNotification "Дедуплицирует через inbox" "PostgreSQL :5432"
        notSender -> notPush "Отправляет сообщение через адаптер платформы"
        notSender -> notStore "Захватывает задания, фиксирует результат и повтор"
        notStore -> pgNotification "Хранит токены и задания" "PostgreSQL :5432"
        notPush -> mockPush "Отправляет запросы APNs, FCM или HMS" "HTTP :9095"

        mockHost -> mockPing "Запускает listener модуля"
        mockHost -> mockPsp "Запускает профиль payment"
        mockHost -> mockPos "Запускает профиль pos"
        mockHost -> mockCourier "Запускает listener модуля"
        mockHost -> mockProd "Запускает listener и Kafka-обработчик"
        mockHost -> mockPush "Запускает listener модуля"
        mockCourier -> mockPsp "Подтверждает оплату у курьера через /_admin/gateway/pay" "HTTP 127.0.0.1:9091"
        mockPsp -> payHttp "Отправляет подписанный вебхук эквайринга" "HTTP :8085"
        mockPos -> payHttp "Отправляет подписанный POS-вебхук" "HTTP :8085"
        mockCourier -> delHttp "Отправляет подписанный вебхук статуса" "HTTP :8087"
        mockProd -> kState "Читает снимок заказа" "Kafka :9092"
        mockProd -> kStatus "Читает статус заказа" "Kafka :9092"
        mockProd -> kDish "Пишет статусы позиций" "Kafka :9092"
        mockProd -> kLead "Пишет lead time" "Kafka :9092"
        mockProd -> mockProdStore "Сохраняет и восстанавливает состояние симуляции"
        customerOrders -> mockPsp "В режиме redirect открывает выданный paymentUrl, если он ведёт на локальный эквайринг" "HTTP, браузерная навигация"

        initJob -> initCatalog "Читает список топиков и их настройки"
        initJob -> kBroker "Создаёт топики через kafka-topics.sh" "Kafka Admin API :9092"
        kBroker -> kController "Использует метаданные KRaft" "Kafka :9093"
        kBroker -> kState "Хранит журнал топика"
        kBroker -> kStatus "Хранит журнал топика"
        kBroker -> kDish "Хранит журнал топика"
        kBroker -> kLead "Хранит журнал топика"
        kBroker -> kPayStatus "Хранит журнал топика"
        kBroker -> kPayLink "Хранит журнал топика"
        kBroker -> kDelivery "Хранит журнал топика"
        kBroker -> kPromo "Хранит компактный журнал топика"
        kBroker -> kDlq "Хранит журналы DLQ"

        promScrape -> auth "Собирает /metrics" "HTTP :8081"
        promScrape -> restaurant "Собирает /metrics" "HTTP :8082"
        promScrape -> menu "Собирает /metrics" "HTTP :8083"
        promScrape -> orders "Собирает /metrics" "HTTP :8084"
        promScrape -> payment "Собирает /metrics" "HTTP :8085"
        promScrape -> loyalty "Собирает /metrics" "HTTP :8086"
        promScrape -> delivery "Собирает /metrics" "HTTP :8087"
        promScrape -> notification "Собирает /metrics" "HTTP :8088"
        promScrape -> promStorage "Сохраняет временные ряды"
        promAlerts -> promStorage "Оценивает правила по временным рядам"
        promQuery -> promStorage "Читает ряды по PromQL"
        grafUi -> grafDash "Отображает подготовленные панели"
        grafDash -> grafSource "Запрашивает ряды для панелей"
        grafSource -> promQuery "Выполняет запросы PromQL" "HTTP :9090"

        // Deployment L2. Порты сверены с Makefile, deploy/compose/infra.yml,
        // deploy/compose/services/*.yml, deploy/compose/monitoring/compose.yml и frontend/nginx.conf.template.
        // Внутренние IP из TEST-NET-1/2 иллюстративны. Compose использует DNS-имена сервисов.
        deploymentEnvironment "Compose" {
            deploymentNode "Локальный компьютер · Compose" "127.0.0.1 для доступа с хоста. Публикации Compose без явного bind IP слушают интерфейсы хоста." "macOS, Docker Desktop" {
                deploymentNode "Веб-браузер" "SPA выполняются на компьютере пользователя. Входные URL на стенде: 127.0.0.1:3000 и 127.0.0.1:3001." "Web Browser" {
                    containerInstance customer
                    containerInstance staffApp
                }
                deploymentNode "Compose bridge · Compose" "Полный профиль make up. IP контейнеров условны. Сервисы обнаруживаются по DNS-имени Compose." "Docker Compose" {
                    deploymentNode "web-app · 192.0.2.10" "HTTP 3000. Хост :3000 → :3000." "nginx-unprivileged 1.27 Alpine · хост :3000 → :3000" {
                        containerInstance customerHost
                    }
                    deploymentNode "web-app-staff · 192.0.2.11" "HTTP 3000. Хост :3001 → :3000." "nginx-unprivileged 1.27 Alpine · хост :3001 → :3000" {
                        containerInstance staffHost
                    }
                    deploymentNode "gateway · 192.0.2.20" "HTTP 8080, метрики 9100. Хост :8080 → :8080. Метрики внутри сети." "Go / Docker · :8080, :9100" {
                        containerInstance gateway
                    }
                    deploymentNode "auth · 192.0.2.21" "HTTP 8081. Хост :8081 → :8081." "Go / Docker · :8081" {
                        containerInstance auth
                    }
                    deploymentNode "restaurant · 192.0.2.22" "HTTP 8082. Хост :8082 → :8082." "Go / Docker · :8082" {
                        containerInstance restaurant
                    }
                    deploymentNode "menu · 192.0.2.23" "HTTP 8083. Хост :8083 → :8083." "Go / Docker · :8083" {
                        containerInstance menu
                    }
                    deploymentNode "orders · 192.0.2.24" "HTTP 8084. Хост :8084 → :8084." "Go / Docker · :8084" {
                        containerInstance orders
                    }
                    deploymentNode "payment · 192.0.2.25" "HTTP 8085. Хост :8085 → :8085." "Go / Docker · :8085" {
                        containerInstance payment
                    }
                    deploymentNode "loyalty · 192.0.2.26" "HTTP 8086. Хост :8086 → :8086." "Go / Docker · :8086" {
                        containerInstance loyalty
                    }
                    deploymentNode "delivery · 192.0.2.27" "HTTP 8087. Хост :8087 → :8087." "Go / Docker · :8087" {
                        containerInstance delivery
                    }
                    deploymentNode "notification · 192.0.2.28" "HTTP 8088. Хост :8088 → :8088." "Go / Docker · :8088" {
                        containerInstance notification
                    }
                    deploymentNode "postgres · 192.0.2.30" "TCP 5432, том pgdata. Хост :5432 → :5432 по умолчанию." "PostgreSQL 17 Alpine · :5432" {
                        containerInstance postgres
                    }
                    deploymentNode "kafka · 192.0.2.31" "TCP 9092 INTERNAL, 9093 CONTROLLER, 29092 EXTERNAL, том kafkadata. Хост :29092 → :29092 по умолчанию." "Apache Kafka 3.9.0 · :9092, :9093, :29092" {
                        containerInstance kafka
                    }
                    deploymentNode "redis · 192.0.2.32" "TCP 6379, профиль redis. Хост :6379 → :6379 по умолчанию." "Redis 7 Alpine · :6379" {
                        containerInstance redis
                    }
                    deploymentNode "kafka-init · 192.0.2.33" "Одноразовый job без listener. Подключается к kafka:9092." "Bash / Kafka 3.9.0 image" {
                        containerInstance kafkaInit
                    }
                    deploymentNode "mock-externals · 192.0.2.40" "HTTP 9090 ping, 9091 PSP, 9092 производство (служебный HTTP), 9093 POS, 9094 курьер, 9095 push. Хост :9090–9099 → :9090–9099. Активные listener :9090–9095." "Go / Docker · :9090–9095" {
                        containerInstance mocks
                    }
                }
            }
            deploymentNode "Публичная сеть" "Адреса внешних ресурсов определяются DNS. HTTPS на TCP 443." "Internet" {
                softwareSystemInstance maps
                softwareSystemInstance images
                softwareSystemInstance fonts
            }
        }

        deploymentEnvironment "Observe" {
            deploymentNode "Локальный компьютер · Observe" "Публикации привязаны к 127.0.0.1. Порты показаны со значениями OBSERVE_* по умолчанию." "macOS, Docker Desktop" {
                deploymentNode "Веб-браузер" "SPA выполняются на компьютере пользователя. Входные URL на стенде: 127.0.0.1:3080 и 127.0.0.1:3081." "Web Browser" {
                    containerInstance customer
                    containerInstance staffApp
                }
                deploymentNode "Compose bridge · Observe" "Полный профиль make observe-up. IP контейнеров условны. Сервисы обнаруживаются по DNS-имени Compose." "Docker Compose" {
                    deploymentNode "web-app · 198.51.100.10" "HTTP 3000. 127.0.0.1:3080 → :3000." "nginx-unprivileged 1.27 Alpine · 127.0.0.1:3080 → :3000" {
                        containerInstance customerHost
                    }
                    deploymentNode "web-app-staff · 198.51.100.11" "HTTP 3000. 127.0.0.1:3081 → :3000." "nginx-unprivileged 1.27 Alpine · 127.0.0.1:3081 → :3000" {
                        containerInstance staffHost
                    }
                    deploymentNode "gateway · 198.51.100.20" "HTTP 8080, метрики 9100. Оба порта внутри сети." "Go / Docker · :8080, :9100" {
                        containerInstance gateway
                    }
                    deploymentNode "auth · 198.51.100.21" "HTTP 8081. Внутри сети." "Go / Docker · :8081" {
                        containerInstance auth
                    }
                    deploymentNode "restaurant · 198.51.100.22" "HTTP 8082. Внутри сети." "Go / Docker · :8082" {
                        containerInstance restaurant
                    }
                    deploymentNode "menu · 198.51.100.23" "HTTP 8083. Внутри сети." "Go / Docker · :8083" {
                        containerInstance menu
                    }
                    deploymentNode "orders · 198.51.100.24" "HTTP 8084. Внутри сети." "Go / Docker · :8084" {
                        containerInstance orders
                    }
                    deploymentNode "payment · 198.51.100.25" "HTTP 8085. Внутри сети." "Go / Docker · :8085" {
                        containerInstance payment
                    }
                    deploymentNode "loyalty · 198.51.100.26" "HTTP 8086. Внутри сети." "Go / Docker · :8086" {
                        containerInstance loyalty
                    }
                    deploymentNode "delivery · 198.51.100.27" "HTTP 8087. Внутри сети." "Go / Docker · :8087" {
                        containerInstance delivery
                    }
                    deploymentNode "notification · 198.51.100.28" "HTTP 8088. Внутри сети." "Go / Docker · :8088" {
                        containerInstance notification
                    }
                    deploymentNode "postgres · 198.51.100.30" "TCP 5432, том pgdata. Внутри сети." "PostgreSQL 17 Alpine · :5432" {
                        containerInstance postgres
                    }
                    deploymentNode "kafka · 198.51.100.31" "TCP 9092 INTERNAL, 9093 CONTROLLER, 29092 EXTERNAL, том kafkadata. Без опубликованных портов." "Apache Kafka 3.9.0 · :9092, :9093, :29092" {
                        containerInstance kafka
                    }
                    deploymentNode "redis · 198.51.100.32" "TCP 6379, профиль redis. Внутри сети." "Redis 7 Alpine · :6379" {
                        containerInstance redis
                    }
                    deploymentNode "kafka-init · 198.51.100.33" "Одноразовый job без listener. Подключается к kafka:9092." "Bash / Kafka 3.9.0 image" {
                        containerInstance kafkaInit
                    }
                    deploymentNode "mock-externals · 198.51.100.40" "HTTP 9090 ping, 9091 PSP, 9092 производство (служебный HTTP), 9093 POS, 9094 курьер, 9095 push. 127.0.0.1:9191 → :9091. Снимок производства на bind mount." "Go / Docker · :9090–9095 · 127.0.0.1:9191 → :9091" {
                        containerInstance mocks
                    }
                    deploymentNode "prometheus · 198.51.100.50" "HTTP 9090, том prometheus-data. 127.0.0.1:9190 → :9090." "Prometheus 3.13.6 · 127.0.0.1:9190 → :9090" {
                        containerInstance prometheus
                    }
                    deploymentNode "grafana · 198.51.100.51" "HTTP 3000, том grafana-data. 127.0.0.1:3030 → :3000." "Grafana 12.4.16 · 127.0.0.1:3030 → :3000" {
                        containerInstance grafana
                    }
                }
            }
            deploymentNode "Публичная сеть" "Адреса внешних ресурсов определяются DNS. HTTPS на TCP 443." "Internet" {
                softwareSystemInstance maps
                softwareSystemInstance images
                softwareSystemInstance fonts
            }
        }


        // Kubernetes smoke. Service IP условные, целевые порты из Helm и deploy/k8s-dev.
        deploymentEnvironment "Kubernetes" {
            deploymentNode "Локальный компьютер · Kubernetes" "Доступ с хоста через loopback." "macOS, Docker Desktop" {
                deploymentNode "Веб-браузер" "food.localhost и staff.food.localhost разрешаются в 127.0.0.1." "HTTP :80" {
                    kbCustomer = containerInstance customer
                    kbStaff = containerInstance staffApp
                }
                deploymentNode "Кластер docker-desktop" "Локальный smoke-стенд. Одна реплика каждого приложения." "Kubernetes" {
                    kbIngress = infrastructureNode "ingress-nginx · 127.0.0.1:80" "Контроллер в namespace ingress-nginx. Хосты localhost, food.localhost и staff.food.localhost." "NGINX Ingress Controller"
                    deploymentNode "Namespace food" "Указаны условные ClusterIP и фактические Service → pod порты." "Kubernetes" {
                        deploymentNode "web-app · 203.0.113.10" "nginx веб-клиента покупателя." "ClusterIP · HTTP :80 → :3000" {
                            kbCustomerHost = containerInstance customerHost
                        }
                        deploymentNode "web-app-staff · 203.0.113.11" "nginx веб-клиента персонала." "ClusterIP · HTTP :80 → :3000" {
                            kbStaffHost = containerInstance staffHost
                        }
                        deploymentNode "gateway · 203.0.113.20" "Маршрутизация API и отдельный HTTP listener метрик." "ClusterIP · HTTP :80 → :8080 · метрики :9100" {
                            kbGateway = containerInstance gateway
                        }
                        deploymentNode "auth · 203.0.113.21" "JWT/JWKS и учётные записи." "ClusterIP · HTTP :80 → :8081" {
                            kbAuth = containerInstance auth
                        }
                        deploymentNode "restaurant · 203.0.113.22" "Каталог ресторанов." "ClusterIP · HTTP :80 → :8082" {
                            kbRestaurant = containerInstance restaurant
                        }
                        deploymentNode "menu · 203.0.113.23" "Меню." "ClusterIP · HTTP :80 → :8083" {
                            kbMenu = containerInstance menu
                        }
                        deploymentNode "orders · 203.0.113.24" "Корзина и заказы." "ClusterIP · HTTP :80 → :8084" {
                            kbOrders = containerInstance orders
                        }
                        deploymentNode "payment · 203.0.113.25" "API оплаты и вебхуки платёжных систем." "ClusterIP · HTTP :80 → :8085" {
                            kbPayment = containerInstance payment
                        }
                        deploymentNode "loyalty · 203.0.113.26" "Акции." "ClusterIP · HTTP :80 → :8086" {
                            kbLoyalty = containerInstance loyalty
                        }
                        deploymentNode "delivery · 203.0.113.27" "Доставка и курьерский вебхук." "ClusterIP · HTTP :80 → :8087" {
                            kbDelivery = containerInstance delivery
                        }
                        deploymentNode "notification · 203.0.113.28" "Уведомления." "ClusterIP · HTTP :80 → :8088" {
                            kbNotification = containerInstance notification
                        }
                        deploymentNode "postgres · 203.0.113.30" "Данные PostgreSQL в emptyDir." "ClusterIP · TCP :5432 → :5432" {
                            kbPostgres = containerInstance postgres
                        }
                        deploymentNode "kafka · 203.0.113.31" "Журналы Kafka в emptyDir." "ClusterIP · TCP :9092 → :9092 · KRaft :9093 внутри pod" {
                            kbKafka = containerInstance kafka
                        }
                        deploymentNode "redis · 203.0.113.32" "Координаты курьеров." "ClusterIP · TCP :6379 → :6379" {
                            kbRedis = containerInstance redis
                        }
                        deploymentNode "mock-externals · 203.0.113.40" "Ping, PSP, служебный HTTP производства, POS, курьер, push." "ClusterIP · HTTP Service/pod :9090–9095" {
                            kbMocks = containerInstance mocks
                        }

                        deploymentNode "Job kafka-topics" "Создаёт топики через kafka:9092." "Kubernetes Job" {
                            containerInstance kafkaInit
                        }
                    }
                }
            }

            deploymentNode "Публичная сеть" "Адреса внешних ресурсов определяются DNS. HTTPS на TCP 443." "Internet" {
                softwareSystemInstance maps
                softwareSystemInstance images
                softwareSystemInstance fonts
            }

            kbCustomer -> kbIngress "Открывает food.localhost и вызывает /api/*" "HTTP :80"
            kbStaff -> kbIngress "Открывает staff.food.localhost и вызывает /api/*" "HTTP :80"
            kbIngress -> kbCustomerHost "Проксирует статику на хосте food.localhost" "HTTP Service :80"
            kbIngress -> kbStaffHost "Проксирует статику на хосте staff.food.localhost" "HTTP Service :80"
            kbIngress -> kbGateway "Проксирует localhost / и /api/* на веб-хостах со снятием префикса" "HTTP Service :80"
            kbIngress -> kbPayment "Маршрутизирует localhost /webhooks/payments" "HTTP Service :80"
            kbIngress -> kbDelivery "Маршрутизирует localhost /webhooks/delivery/status" "HTTP Service :80"
        }

    }

    views {
        systemContext platform "C4-L1-Context" "Роли пользователей, внешние веб-ресурсы и контур интеграций учебного стенда." {
            include *
            autoLayout lr
        }

        container platform "C4-L2-Containers" "HTTP API, собственные БД сервисов, события Kafka и локальный мониторинг." {
            include *
            include mocks
            autoLayout lr
        }

        // L3 охватывает все контейнеры основного контура и единый процесс внешних моков.
        component customer "C4-L3-Customer-SPA" {
            include "->element.parent==customer->"
            autoLayout lr
        }
        component staffApp "C4-L3-Staff-SPA" {
            include "->element.parent==staffApp->"
            autoLayout lr
        }
        component customerHost "C4-L3-Customer-Nginx" {
            include "->element.parent==customerHost->"
            autoLayout lr
        }
        component staffHost "C4-L3-Staff-Nginx" {
            include "->element.parent==staffHost->"
            autoLayout lr
        }
        component gateway "C4-L3-Gateway" {
            include "->element.parent==gateway->"
            autoLayout lr
        }
        component auth "C4-L3-Auth" {
            include "->element.parent==auth->"
            autoLayout lr
        }
        component restaurant "C4-L3-Restaurant" {
            include "->element.parent==restaurant->"
            autoLayout lr
        }
        component menu "C4-L3-Menu" {
            include "->element.parent==menu->"
            autoLayout lr
        }
        component orders "C4-L3-Orders" {
            include "->element.parent==orders->"
            autoLayout lr
        }
        component payment "C4-L3-Payment" {
            include "->element.parent==payment->"
            autoLayout lr
        }
        component loyalty "C4-L3-Loyalty" {
            include "->element.parent==loyalty->"
            autoLayout lr
        }
        component delivery "C4-L3-Delivery" {
            include "->element.parent==delivery->"
            autoLayout lr
        }
        component notification "C4-L3-Notification" {
            include "->element.parent==notification->"
            autoLayout lr
        }
        component postgres "C4-L3-PostgreSQL" {
            include "->element.parent==postgres->"
            autoLayout lr
        }
        component kafka "C4-L3-Kafka" {
            include "->element.parent==kafka->"
            autoLayout lr
        }
        component kafkaInit "C4-L3-Kafka-Init" {
            include "->element.parent==kafkaInit->"
            autoLayout lr
        }
        component redis "C4-L3-Redis" {
            include "->element.parent==redis->"
            autoLayout lr
        }
        component prometheus "C4-L3-Prometheus" {
            include "->element.parent==prometheus->"
            autoLayout lr
        }
        component grafana "C4-L3-Grafana" {
            include "->element.parent==grafana->"
            autoLayout lr
        }
        component mocks "C4-L3-Mock-Externals" {
            include "->element.parent==mocks->"
            autoLayout lr
        }

        deployment * "Compose" "C4-Deployment-Compose" "make up, полный профиль с JWKS и Redis. Порты хоста соответствуют конфигурации по умолчанию." {
            include *
            autoLayout lr
        }

        deployment * "Observe" "C4-Deployment-Observe" "make observe-up. UI, PSP и мониторинг опубликованы только на 127.0.0.1. Go API и хранилища внутри bridge." {
            include *
            autoLayout lr
        }

        deployment * "Kubernetes" "C4-Deployment-Kubernetes" "make k8s-smoke-perimeter. Ingress :80, Service ClusterIP и целевые порты pod. IP сети food условные." {
            include *
            exclude relationship.tag==ComposeWebRoute
            autoLayout lr
        }

        styles {
            element "Person" {
                shape Person
                background #163450
                color #ffffff
            }
            element "Software System" {
                background #175681
                color #ffffff
            }
            element "Container" {
                background #176d91
                color #ffffff
            }
            element "Component" {
                background #e2eff6
                color #102c43
            }
            element "Browser" {
                shape WebBrowser
            }
            element "Database" {
                shape Cylinder
                background #21645b
                color #ffffff
            }
            element "Broker" {
                shape Pipe
                background #79511a
                color #ffffff
            }
            element "Observability" {
                background #60447a
                color #ffffff
            }
            element "External" {
                background #4b5664
                color #ffffff
            }
            relationship "Relationship" {
                color #4c6275
                routing Orthogonal
                fontSize 20
            }
        }
    }
}

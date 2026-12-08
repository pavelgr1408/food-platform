# FP-08. Учебный каталог и приёмка

## Точки

Все точки вымышлены. Часы указаны по Москве. В таблице приведены последние три цифры ID, полный префикс — `a1000000-0000-4000-8000-000000000`.

| ID | Город и точка | Доставка | График и сценарий |
| --- | --- | --- | --- |
| 001 | Москва, Тверская | 5 км | 09:00–22:00, есть календарные исключения. Основной маршрут с доставкой или самовывозом. «Брауни» в стоп-листе. |
| 002 | Москва, Арбат | 3 км | 10:00–23:00, в пятницу и субботу до 02:00 следующего дня. Отдельно недоступны «Чикен бургер» и модификатор «Сыр чеддер». «Брауни» доступен. |
| 003 | Москва, Парк Горького | Только самовывоз | 08:00–20:00. В поиске рядом с киоском фильтр доставки даёт подсказку `pickup`. |
| 004 | Санкт-Петербург, Невский | 4 км | Круглосуточно. Точка локальной акции действующего учебного владельца. |
| 005 | Казань, Баумана | 3 км | 09:00–21:00. Третий город для проверки национальной акции. |
| 006 | Москва, закрытая точка | Скрыта | Не попадает в выдачу. Карточка возвращает `RESTAURANT_NOT_FOUND`, запрос к сервису меню — `MENU_NOT_FOUND`. |
| 007 | Москва, Сокол | 1,8 км | В будни 08:00–20:00, в выходные 10:00–18:00. «Куриные крылья BBQ» в стоп-листе только этой точки. |
| 008 | Санкт-Петербург, Васильевский | 2,3 км | В будни 11:00–22:00, в выходные 12:00–23:00. Ночной слот доступен на Невском и недоступен здесь. |

Сокол и Васильевский выбраны для сравнения зон и расписаний внутри тех же городов. Для демонстрации охвата FP-09 подготавливает локальную процентную скидку на Невском и национальную фиксированную скидку на самовывоз. Публичный список без ID ресторана и карточки Тверской, Баумана и Васильевского видят только национальную акцию. Карточка Невского видит обе. Приёмка цены отдельно учитывает условия применимости и приоритет акций. [Правила FP-05](fp05-uc-research.md), [план FP-09](defense-roadmap.md#fp-09)

## Меню и фотографии

В семи активных точках по восемь категорий и пять позиций в каждой, всего 280 позиций по ресторанным ID. Для бургеров, сэндвичей, закусок, кофе и других подходящих блюд есть платные и бесплатные модификаторы. Цены хранятся в целых копейках. У киоска остались своя цена и набор модификаторов «BLT Классик». ID уже существовавших ресторанов, категорий, блюд и модификаторов сохранены. [Рестораны](../services/restaurant/internal/seed/restaurants.json), [меню](../services/menu/internal/seed/menus.json)

Маршрут показа фотографий проходит от Тверской или Невского через «BLT Классик» с двойным беконом и колу до корзины и заказа. «Брауни» нужен для визуального сравнения стоп-листа Тверской и доступной позиции Арбата. По этому набору и для всех активных точек фото выбираются по стабильным ID из файлов сборки. Остальные блюда используют существующие иллюстрации по категории. Для MSW добавлены свои соответствия, включая обложку точки у вокзала, бургер и лимонад.

В наборе 13 WebP, 951 516 байт, 34 привязки к ID. Обложки 896 × 504, блюда 480 × 480. В режиме `real` файловая часть сборки `dist` выросла на 954 577 байт относительно `2e49734`. Манифест содержит пути, SHA-256, источник и условия использования. Изображения созданы встроенным инструментом OpenAI ImageGen как фотореалистичные сцены вымышленной сети и предметные снимки блюд без логотипов, текста и узнаваемых людей. [Файлы WebP](../frontend/apps/web-app/public/demo-catalog/), [манифест](../frontend/apps/web-app/src/components/demo-catalog-images.json), [условия использования](https://openai.com/policies/terms-of-use/)

<details>
<summary>Промпты ImageGen</summary>

Общая часть промпта начинается с `Photorealistic natural editorial catalog photograph for a fictional Russian burger chain. Subject: [subject]. [composition]. No visible people, logos, text, watermarks or signage.`

| Файл | Subject |
| --- | --- |
| `tverskaya.webp` | cozy Moscow burger cafe, warm wood and tall street windows, quiet tabletop and chairs |
| `arbat.webp` | Moscow late-night burger café window from inside, warm evening light, dark blue pedestrian street beyond |
| `gorky.webp` | small modern park takeaway kiosk by trees, service window and timber exterior |
| `nevsky.webp` | Saint Petersburg burger cafe in a historic building, high ceiling, green tile counter and tall arched windows |
| `baumana.webp` | modern burger cafe in Kazan, warm brick, geometric teal tiles and simple sunny tables |
| `sokol.webp` | small Moscow neighborhood corner cafe, modest cream walls with forest-green accents and morning daylight |
| `vasilievsky.webp` | Saint Petersburg riverside casual restaurant, pale stone walls, blue upholstery and daylight |
| `blt-classic.webp` | single burger with crispy bacon, lettuce, juicy tomato and creamy house sauce on a soft toasted brioche bun, centered |
| `cola.webp` | clear takeaway glass of cola with ice and condensation, centered on matte neutral tabletop |
| `brownie.webp` | single square of dark chocolate walnut brownie with a crinkled crust and visible walnut pieces, centered |
| `mock-burger.webp` | single cheeseburger with beef patty, melting cheese and house sauce on toasted brioche, centered with full product visible |
| `mock-lemonade.webp` | tall plain glass of cloudy homemade lemon lemonade with ice and fresh lemon, centered, no straw |
| `mock-station.webp` | compact modern burger cafe in the station district of Moscow, street-facing windows, bright morning, wide landscape composition |

Для первых семи обложек использована композиция `Wide landscape composition, central subject, comfortable neighborhood atmosphere.` Для трёх блюд реального каталога — `Square composition with the entire product centered, warm natural side lighting.` Для обложки у вокзала — `Wide 16:9 composition.` Для блюд MSW — `Square composition, unprinted packaging, natural side lighting.`

</details>

## Воспроизведение

1. На разрешённом выделенном стенде запустить сервисы `restaurant` и `menu` с `SEED_ON_START=true` и покупательский клиент из той же версии. После первого обновления меню изменит версию из-за смены содержимого. Повторный запуск с тем же seed должен сохранить ID, доступность позиций и версию меню. Использовать выделенные учебные данные, так как изменившийся seed возвращает доступность меню к значениям фикстуры. [Регламент стенда](dev.md#локальный-стенд-с-grafana-и-prometheus), [хранилище меню](../services/menu/internal/store/store.go)
2. Проверить поиск с `deliveryOnly=true&radiusMeters=3000` в точке `55.8054,37.5159` и за зоной Сокола в `55.8254,37.5159`. В первом случае есть доставка Сокола, во втором — подсказка `pickup`. На Арбате интервал с 01:00 до 01:30 в субботу покрыт графиком, с 01:45 до 02:15 — нет. Сравнить Невский и Васильевский в субботу с 02:00 до 02:30.
3. Проверить `make contract-check SCENARIO=catalog` и Postman-коллекции Restaurant и Menu. Два «BLT Классик» с двойным беконом на Тверской стоят 87 600 копеек. «Брауни» Тверской даёт `ITEM_UNAVAILABLE`, ID того же блюда Арбата в корзине Тверской — `ITEM_NOT_FOUND`. Проверки акций выполняются после подготовки FP-09. [Коллекция Restaurant](../postman/restaurant/restaurant.postman_collection.json), [коллекция Menu](../postman/menu/menu.postman_collection.json)
4. Снять исходный замер на версии до FP-08 и повторить с новыми WebP на актуальной сборке. Пройти список, карточку ресторана, меню, модальное окно, корзину и заказ в чистом контексте с сетью и с блокировкой внешних ресурсов. Для фото проверять HTTP 200, `image/webp`, декодирование и собственный origin. Для отсутствующего и повреждённого файла проверить резервную иллюстрацию и возможность добавить блюдо. [Протокол FP-07](fp07-catalog-images.md#сетевой-прогон-в-fp-08)

## Результаты проверок

- Локальные Go-тесты меню, ресторана, домена, HTTP и сервисного слоя orders и loyalty прошли. Проверены зоны, подсказка самовывоза, интервалы расписания, расчёт корзины и независимость доступности. Сверка с базовой версией сохранила шесть старых ресторанов и 78 прежних ID категорий, позиций и модификаторов. Интеграционные тесты PostgreSQL требуют отдельного тестового экземпляра.
- `make web-check` прошёл, включая 126 тестов и сборку обоих приложений. В jsdom проверена иллюстрация на событии ошибки фото и доступность кнопки добавления блюда. Все 13 WebP совпали с манифестом и файлами в сборке, декодирование проверено через `dwebp`.
- Браузерный прогон и проверка повторного сидирования на стенде остаются открыты. FP-01 на порту 3180 не отвечал. Локальный `make web-e2e` остановился до запуска сценариев, поскольку Vite получил `EPERM` при открытии loopback. Отдельный запуск Chrome завершился с `SIGABRT` до открытия файлов.

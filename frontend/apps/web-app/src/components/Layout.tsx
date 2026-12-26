import { useEffect, useSyncExternalStore } from "react";
import { Link, NavLink, Outlet, useLocation } from "react-router";
import { formatMoney } from "@fp/shared";
import { Icon, PageContainer, SkipLink, Wordmark, brandName, buttonStyle } from "@fp/ui";
import { useAuth } from "../app/auth";
import { useCart } from "../lib/cart";

const MQ = "(min-width: 1024px)";
const subscribeMq = (onChange: () => void) => {
  if (!window.matchMedia) return () => undefined;
  const query = window.matchMedia(MQ);
  query.addEventListener("change", onChange);
  return () => query.removeEventListener("change", onChange);
};

function MobileNavigation({ count, profileTo, profileLabel }: { count: number; profileTo: string; profileLabel: string }) {
  const tab = "flex min-h-[60px] min-w-0 flex-1 flex-col items-center justify-center gap-0.5 text-xs font-semibold text-muted aria-[current=page]:bg-highlight aria-[current=page]:text-success-strong";
  return (
    <nav aria-label="Разделы" className="fixed inset-x-0 bottom-0 z-30 flex border-t border-line bg-white pb-[env(safe-area-inset-bottom)]">
      <NavLink to="/" end className={tab}><Icon name="store" />Рестораны</NavLink>
      <NavLink to="/promotions" className={tab}><Icon name="tag" />Акции</NavLink>
      <NavLink to="/orders" className={tab}><Icon name="orders" />Заказы</NavLink>
      <NavLink to="/cart" className={tab}>
        <span className="relative">
          <Icon name="bag" />
          {count > 0 ? <span className="absolute -end-3 -top-2 min-w-5 rounded-full bg-action px-1 text-center text-xs text-white">{count}</span> : null}
        </span>
        Корзина
      </NavLink>
      <NavLink to={profileTo} className={tab}><Icon name="user" />{profileLabel}</NavLink>
    </nav>
  );
}

export function Layout() {
  const auth = useAuth();
  const { count, cart } = useCart();
  const { pathname, hash } = useLocation();
  const desktop = useSyncExternalStore(subscribeMq, () => window.matchMedia?.(MQ).matches ?? true, () => true);
  useEffect(() => { if (!hash) window.scrollTo({ top: 0 }); }, [pathname, hash]);

  const profileTo = auth.status === "user" ? "/profile" : "/login";
  const profileLabel = auth.status === "user" ? "Профиль" : "Войти";
  const total = cart && count > 0 ? formatMoney(cart.total.amount, cart.total.currency) : null;
  const navLink = buttonStyle("ghost", "md", "aria-[current=page]:bg-highlight aria-[current=page]:text-success-strong");
  const cartName = total ? `Корзина · ${total}` : "Корзина";

  return (
    <div className="flex min-h-dvh flex-col">
      <SkipLink />
      <header className="sticky top-0 z-30 border-b border-line bg-white">
        <div className="fp-container fp-header flex items-center justify-between gap-3">
          <Link to="/" aria-label={`${brandName || "Заказ еды"} — на главную`} className="inline-flex min-h-11 items-center rounded-input"><Wordmark /></Link>
          {desktop ? (
            <nav aria-label="Основная" className="flex items-center gap-1">
              <NavLink to="/" end className={navLink}><Icon name="store" />Рестораны</NavLink>
              <NavLink to="/promotions" className={navLink}><Icon name="tag" />Акции</NavLink>
              <NavLink to="/orders" className={navLink}><Icon name="orders" />Мои заказы</NavLink>
              <NavLink to={profileTo} className={navLink}><Icon name="user" />{profileLabel}</NavLink>
              <NavLink to="/cart" className={buttonStyle(total ? "primary" : "secondary", "md", "ml-2 fp-financial")}>
                <Icon name="bag" />{cartName}
              </NavLink>
            </nav>
          ) : total ? (
            <Link to="/cart" aria-label={cartName} className={buttonStyle("secondary", "md", "fp-financial")}><Icon name="bag" />{total}</Link>
          ) : null}
        </div>
      </header>

      <PageContainer className="pb-[calc(var(--lt-mobile-nav)+2.5rem)] pt-5 md:pt-8 lg:pb-12"><Outlet /></PageContainer>
      {!desktop ? <MobileNavigation count={count} profileTo={profileTo} profileLabel={profileLabel} /> : null}
    </div>
  );
}

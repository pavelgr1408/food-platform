import { useEffect } from "react";
import { Link, NavLink, Outlet, useLocation } from "react-router";
import { Button, Icon, PageContainer, SkipLink, Wordmark, brandName, fullAddress, type IconName } from "@fp/ui";
import { useStaffAuth } from "../app/auth";
import { useWorkplace } from "../app/workplace";

const ROLE_LABEL: Record<string, string> = { STAFF: "Кассир", FRANCHISE_OWNER: "Владелец", HQ_STAFF: "Головной офис" };

function StaffNavigation({ canPromotions }: { canPromotions: boolean }) {
  const sections: { to: string; label: string; icon: IconName }[] = [
    { to: "/", label: "Касса", icon: "orders" },
    { to: "/fax", label: "Заказ по факсу", icon: "fax" },
  ];
  if (canPromotions) sections.push({ to: "/promotions", label: "Акции", icon: "tag" });
  return (
    <nav aria-label="Разделы" className="flex flex-wrap gap-1 lg:flex-col">
      {sections.map(({ to, label, icon }) => (
        <NavLink key={to} to={to} end={to === "/"} className="flex min-h-11 items-center gap-2 rounded-input px-3 text-sm font-semibold text-muted hover:bg-secondary aria-[current=page]:bg-highlight aria-[current=page]:text-success-strong">
          <Icon name={icon} />{label}
        </NavLink>
      ))}
    </nav>
  );
}

export function Shell() {
  const auth = useStaffAuth();
  const wp = useWorkplace();
  const { pathname, hash } = useLocation();
  useEffect(() => { if (!hash) window.scrollTo({ top: 0 }); }, [pathname, hash]);

  const role = auth.principal?.roles.map((r) => ROLE_LABEL[r] ?? r)[0] ?? "";

  return (
    <div className="min-h-dvh">
      <SkipLink />
      <header className="border-b border-line bg-white lg:sticky lg:top-0 lg:z-30">
        <div className="fp-container fp-header flex flex-wrap items-center justify-between gap-x-6 gap-y-2 py-2">
          <Link to="/" className="rounded-input" aria-label={brandName ? `${brandName}, касса — на главный экран` : "Касса — на главный экран"}><Wordmark section="Касса" /></Link>
          <div className="ml-auto flex w-full min-w-0 flex-wrap items-center gap-x-4 gap-y-2 sm:w-auto sm:max-w-full sm:justify-end">
            {wp.restaurants.length > 1 ? (
              <select aria-label="Рабочий ресторан" value={wp.current?.id} onChange={(e) => wp.select(e.target.value)}
                className="fp-control !w-auto max-w-full sm:max-w-56">
                {wp.restaurants.map((r) => <option key={r.id} value={r.id}>{r.name}</option>)}
              </select>
            ) : wp.current ? (
              <p className="order-last w-full min-w-0 break-words text-sm leading-tight sm:order-none sm:w-auto">
                <span className="block font-semibold">{wp.current.name}</span>
                <span className="text-muted">{fullAddress(wp.current)}</span>
              </p>
            ) : null}
            {role ? <p className="min-w-0 break-words text-sm text-muted">{role}{auth.principal ? ` · ${auth.principal.phone}` : ""}</p> : null}
            <Button variant="secondary" onClick={() => void auth.logout()}>Выйти</Button>
          </div>
        </div>
      </header>
      <div className="fp-container grid grid-cols-1 gap-4 pt-3 lg:grid-cols-[224px_minmax(0,1fr)] lg:gap-8 lg:pt-6">
        <aside className="min-w-0 border-b border-line pb-2 lg:sticky lg:top-[calc(var(--lt-header-height)+1.5rem)] lg:self-start lg:rounded-card lg:border lg:bg-white lg:p-3">
          <StaffNavigation canPromotions={auth.canPromotions} />
        </aside>
        <PageContainer className="!px-0 pb-12"><Outlet /></PageContainer>
      </div>
    </div>
  );
}

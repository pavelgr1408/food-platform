import { useState } from "react";
import { useMutation } from "@tanstack/react-query";
import type { Order } from "@fp/api";
import { useApi } from "../app/api-context";
import { errorText } from "../lib/errors";
import { localOrders } from "../lib/local";
import { Button, Notice } from "./ui";

export function GuestOrderRecovery({ orderId, onRecovered }: { orderId?: string; onRecovered: (order: Order) => void }) {
  const api = useApi();
  const [id, setId] = useState(orderId ?? "");
  const [code, setCode] = useState("");
  const recovery = useMutation({
    mutationFn: async () => {
      await api.orders.recoverGuest(id.trim(), code.trim());
      return api.orders.get(id.trim());
    },
    onSuccess(order) {
      localOrders.add({
        id: order.id, number: order.number, restaurantId: order.restaurantId, createdAt: order.createdAt,
        totalAmount: order.total.amount, currency: order.total.currency,
      });
      setCode("");
      onRecovered(order);
    },
  });
  return (
    <details className="my-4 rounded-card border border-ink/20 p-4 text-left">
      <summary className="cursor-pointer font-semibold">Восстановить доступ к гостевому заказу</summary>
      <form className="mt-3 grid gap-3" onSubmit={(event) => { event.preventDefault(); recovery.mutate(); }}>
        <p className="text-sm text-muted">Код восстановления можно получить у сотрудника ресторана при личном обращении.</p>
        {!orderId ? <label className="grid gap-1">
          ID заказа
          <input className="rounded-input border border-ink/30 px-3 py-2" value={id} onChange={(e) => setId(e.target.value)} required />
        </label> : null}
        <label className="grid gap-1">
          Код восстановления
          <input className="rounded-input border border-ink/30 px-3 py-2" autoComplete="off" spellCheck={false}
            value={code} onChange={(e) => setCode(e.target.value)} required />
        </label>
        <Button type="submit" disabled={recovery.isPending || code.trim().length !== 43}>Открыть заказ</Button>
        {recovery.error ? <Notice>{errorText(recovery.error)}</Notice> : null}
      </form>
    </details>
  );
}

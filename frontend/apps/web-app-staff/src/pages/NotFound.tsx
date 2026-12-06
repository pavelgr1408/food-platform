import { Link } from "react-router";
import { Empty, buttonStyle } from "@fp/ui";

export function NotFound() {
  return (
    <Empty page title="Такой страницы нет">
      <Link to="/" className={buttonStyle("secondary")}>На кассу</Link>
    </Empty>
  );
}

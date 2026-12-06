import { Link } from "react-router";
import { Empty, buttonStyle } from "../components/ui";
export const NotFound = () => <Empty page title="Страница не найдена"><Link to="/" className={buttonStyle("secondary")}>На главную</Link></Empty>;

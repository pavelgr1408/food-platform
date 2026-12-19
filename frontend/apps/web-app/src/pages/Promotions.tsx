import { Link } from "react-router";
import { PromotionCatalog } from "../components/PromotionCatalog";
import { PageTitle, buttonStyle } from "../components/ui";

export function Promotions() {
  return (
    <>
      <PageTitle sub="Национальные предложения сети «Робот и точка»"
        actions={<Link to="/" className={buttonStyle("primary")}>Выбрать ресторан</Link>}>
        Акции
      </PageTitle>
      <PromotionCatalog />
    </>
  );
}

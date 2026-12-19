import type { MouseEvent } from "react";
import { useTranslation } from "react-i18next";
import type { LegalPage } from "./routes";

export type { LegalPage };

interface LegalViewProps {
  page: LegalPage;
  homeHref: string;
  onBack: (e: MouseEvent<HTMLAnchorElement>) => void;
}

export function LegalView({ page, homeHref, onBack }: LegalViewProps) {
  const { t } = useTranslation();
  const title = t(`legal.${page}.title`);
  const paragraphs = t(`legal.${page}.paragraphs`, { returnObjects: true }) as string[];

  return (
    <article className="card legal-card">
      <a href={homeHref} className="ghost-btn link-btn" onClick={onBack}>
        {t("common.backHome")}
      </a>
      <h1>{title}</h1>
      {paragraphs.map((p, idx) => (
        <p key={idx} className="legal-p">
          {p}
        </p>
      ))}
    </article>
  );
}

import type { ReactNode } from "react";
import { Reveal } from "./Reveal";

export function SectionHead({
  label,
  title,
  lede,
  className,
  children,
}: {
  label: string;
  title: ReactNode;
  lede?: ReactNode;
  className?: string;
  children?: ReactNode;
}) {
  return (
    <Reveal className={`section-head${className ? ` ${className}` : ""}`}>
      <p className="label">{label}</p>
      <h2>{title}</h2>
      {lede ? <p className="section-lede">{lede}</p> : null}
      {children}
    </Reveal>
  );
}

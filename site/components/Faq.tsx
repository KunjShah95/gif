import { FAQS } from "@/lib/site";
import { Reveal } from "./Reveal";
import { SectionHead } from "./SectionHead";

// Answers are always visible, never collapsed: crawlers and AI answer
// engines read them as plain text, and so do people skimming.
export function Faq() {
  return (
    <section className="section" id="faq">
      <div className="wrap">
        <SectionHead
          label="Questions"
          title={
            <>
              Straight answers, <em>no fine print.</em>
            </>
          }
        />

        <dl className="faq">
          {FAQS.map((item) => (
            <Reveal key={item.q} className="faq-row">
              <dt>
                <h3>{item.q}</h3>
              </dt>
              <dd>{item.a}</dd>
            </Reveal>
          ))}
        </dl>
      </div>
    </section>
  );
}

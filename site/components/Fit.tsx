import { FITS } from "@/lib/site";
import { Reveal } from "./Reveal";
import { SectionHead } from "./SectionHead";

export function Fit() {
  return (
    <section className="section" id="compare">
      <div className="wrap">
        <SectionHead
          label="Where it fits"
          title={
            <>
              Pick the agent that suits <em>the job.</em>
            </>
          }
          lede="Terminal coding agents overlap a lot. Here is an honest guide to when each one is the better choice, GIF included."
        />

        <Reveal>
          <ul className="fit">
            {FITS.map((fit) => (
              <li
                key={fit.name}
                className={fit.name === "GIF" ? "is-gif" : undefined}
                data-glow
              >
                <span className="fit-name">{fit.name}</span>
                <p>
                  Choose it when {fit.pick}
                </p>
              </li>
            ))}
          </ul>
        </Reveal>
      </div>
    </section>
  );
}

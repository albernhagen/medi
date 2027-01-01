// The Admin page's Status section (MEDI-609): it reads the status itself, so it loads and fails apart
// from the Invites section above it.
import { withOwnerApi } from "./load";
import {
  CAP_LABELS,
  candidateText,
  capText,
  dayEndText,
  JOB_LABELS,
  jobText,
  tomerVideoText,
  type AdminStatusResult,
  type PlaceCandidate,
  type StatusText,
} from "./status";

export async function StatusSection() {
  return <StatusView result={await withOwnerApi("admin", (api) => api.getAdminStatus())} />;
}

function Line({
  label,
  text,
  more,
}: {
  label: string;
  text: StatusText;
  more?: string | undefined;
}) {
  return (
    <li>
      <p className="status-name">{label}</p>
      <p className="muted status-text">
        {text.before} {text.word ? <strong>{text.word}</strong> : null} {text.after}
      </p>
      {more ? <p className="muted status-text">{more}</p> : null}
    </li>
  );
}

/** The spots the owner may add to the official places (MEDI-848), by pull request. */
function Candidates({ list }: { list: PlaceCandidate[] | null }) {
  return (
    <>
      <h3 id="status-candidates">Candidates for official places</h3>
      <p className="muted">
        {list === null
          ? "The candidates didn't load. Reload the page in a few minutes."
          : list.length === 0
            ? "None yet. No two users have custom places within 1 mile of each other."
            : "Custom places that two or more users saved within 1 mile of each other. To add one, open a pull request on the official places file."}
      </p>
      {list?.length ? (
        <ul className="area-list" aria-labelledby="status-candidates">
          {list.map((place, i) => (
            <Line key={i} label={place.name} text={{ before: candidateText(place) }} />
          ))}
        </ul>
      ) : null}
    </>
  );
}

export function StatusView({ result }: { result: AdminStatusResult }) {
  if (!result.ok) {
    return (
      <section className="state-message" role="alert">
        <p>The status didn&apos;t load. Reload the page in a few minutes.</p>
      </section>
    );
  }
  return (
    <>
      <h3 id="status-jobs">Daily jobs</h3>
      <ul className="area-list" aria-labelledby="status-jobs">
        {result.jobs.map((job) => (
          <Line
            key={job.job}
            label={JOB_LABELS[job.job]}
            text={jobText(job)}
            more={job.job === "tomer_video" ? tomerVideoText(result.tomerVideo) : undefined}
          />
        ))}
      </ul>
      <h3 id="status-caps">Used today</h3>
      <p className="muted">{dayEndText(result.dayEndsAt)}</p>
      <ul className="area-list" aria-labelledby="status-caps">
        {result.caps.map((cap) => (
          <Line key={cap.name} label={CAP_LABELS[cap.name].label} text={capText(cap)} />
        ))}
      </ul>
      <Candidates list={result.candidates} />
    </>
  );
}

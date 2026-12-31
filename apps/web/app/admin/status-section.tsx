// The Admin page's Status section (MEDI-609): it reads the status itself, so it loads and fails apart
// from the Invites section above it.
import { withOwnerApi } from "./load";
import {
  CAP_LABELS,
  capText,
  dayEndText,
  JOB_LABELS,
  jobText,
  type AdminStatusResult,
  type StatusText,
} from "./status";

export async function StatusSection() {
  return <StatusView result={await withOwnerApi("admin", (api) => api.getAdminStatus())} />;
}

function Line({ label, text }: { label: string; text: StatusText }) {
  return (
    <li>
      <p className="status-name">{label}</p>
      <p className="muted status-text">
        {text.before} {text.word ? <strong>{text.word}</strong> : null} {text.after}
      </p>
    </li>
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
          <Line key={job.job} label={JOB_LABELS[job.job]} text={jobText(job)} />
        ))}
      </ul>
      <h3 id="status-caps">Used today</h3>
      <p className="muted">{dayEndText(result.dayEndsAt)}</p>
      <ul className="area-list" aria-labelledby="status-caps">
        {result.caps.map((cap) => (
          <Line key={cap.name} label={CAP_LABELS[cap.name].label} text={capText(cap)} />
        ))}
      </ul>
    </>
  );
}

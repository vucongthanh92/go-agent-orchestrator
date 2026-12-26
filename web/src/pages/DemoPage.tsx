import { useReducer, useState } from 'react'
import { actions, demoReducer, stages } from '../features/demo/model'
import styles from './DemoPage.module.css'

const details = [
  [
    'Planner · Codex Primary',
    'Proposed scope: credit.go only. Count unique event IDs with a set. No dependency or policy changes.',
  ],
  [
    'Test author · Gemini Assistant',
    'Synthetic acceptance cases: [E1,E1] → 100; [E1,E2] → 200; [] → 0. Approving here freezes only this demo display.',
  ],
  [
    'Developer · Codex Primary',
    'Simulate a scoped change to count unique IDs. No files or source code will be written.',
  ],
  [
    'Independent executor',
    'Simulate three passing checks against the example cases. No command or test runner is executed.',
  ],
  [
    'Reviewer · separate role',
    'Simulate an independent review of scope and test evidence. This is illustrative, not a real review verdict.',
  ],
  [
    'Publisher · separate authority',
    'Inspect the draft preview before simulating publication. No branch, commit or GitHub PR will be created.',
  ],
  [
    'Human review',
    'The simulated draft is ready. In the real workflow, CI and a human review the exact head before a human merges.',
  ],
]

export function DemoPage() {
  const [run, dispatch] = useReducer(demoReducer, null)
  const [title, setTitle] = useState('Fix duplicate event credits')
  const [project, setProject] = useState('example/credit-fixture')
  const [confirmed, setConfirmed] = useState(false)
  const [showEvidence, setShowEvidence] = useState(false)
  const terminal = run && (run.cancelled || run.stage === stages.length - 1)

  function reset() {
    dispatch({ type: 'reset' })
    setConfirmed(false)
    setShowEvidence(false)
  }

  return (
    <div className={styles.page}>
      <header className={styles.heading}>
        <p className={styles.eyebrow}>Interactive workspace · demo mode</p>
        <h1>From an idea to a reviewed change.</h1>
        <p>Walk through the checkpoints. You decide when the next step begins.</p>
      </header>
      <div className={styles.notice}>
        <strong>Simulation only — no connected services.</strong>
        <span>
          {' '}
          All data stays in React memory. Reloading or leaving this page clears the demo.
        </span>
      </div>
      {!run ? (
        <div className={styles.columns}>
          <section className={styles.card}>
            <p className={styles.eyebrow}>01 / Create a task</p>
            <h2>What shall we work on?</h2>
            <form
              onSubmit={(event) => {
                event.preventDefault()
                dispatch({ type: 'create', title, project })
              }}
            >
              <label htmlFor="project">Demo project</label>
              <select
                id="project"
                value={project}
                onChange={(event) => setProject(event.target.value)}
              >
                <option>example/credit-fixture</option>
                <option>example/billing-sandbox</option>
              </select>
              <label htmlFor="task-title">Task title</label>
              <input
                id="task-title"
                required
                maxLength={120}
                value={title}
                onChange={(event) => setTitle(event.target.value)}
              />
              <p className={styles.hint}>
                The fixture always demonstrates unique event credits, regardless of the title.
              </p>
              <button className={styles.primary} disabled={!title.trim()} type="submit">
                Create demo task
              </button>
            </form>
          </section>
          <aside className={styles.card}>
            <p className={styles.eyebrow}>The working agreement</p>
            <h2>Small steps. Explicit gates.</h2>
            <ol className={styles.introList}>
              <li>Review a proposed plan.</li>
              <li>Freeze the acceptance tests.</li>
              <li>Implement, independently verify and review.</li>
              <li>Authorize a draft, then hand off to a human.</li>
            </ol>
            <p>
              Codex is the primary agent. Gemini is the bounded subagent. Roles and priorities do
              not grant approval rights.
            </p>
          </aside>
        </div>
      ) : (
        <>
          <div className={styles.runHeading}>
            <div>
              <p className={styles.eyebrow}>{run.project} / demo-run-01</p>
              <h2>{run.title}</h2>
            </div>
            <button className={styles.secondary} onClick={reset}>
              Reset demo
            </button>
          </div>
          <div className={styles.columns}>
            <section className={styles.card} aria-label="Demo pipeline">
              <div className={styles.sectionTitle}>
                <h2>Workspace pipeline</h2>
                <span>Mock evidence</span>
              </div>
              <ol className={styles.timeline}>
                {stages.map((stage, index) => (
                  <li
                    key={stage}
                    className={index === run.stage ? styles.current : ''}
                    aria-current={index === run.stage ? 'step' : undefined}
                  >
                    <span className={styles.number}>{index + 1}</span>
                    <div>
                      <h3>{stage}</h3>
                      <p>
                        {index < run.stage
                          ? 'Simulated complete'
                          : index === run.stage
                            ? run.cancelled
                              ? 'Demo cancelled'
                              : 'Current checkpoint'
                            : 'Waiting'}
                      </p>
                    </div>
                  </li>
                ))}
              </ol>
              <button
                className={styles.textButton}
                aria-expanded={showEvidence}
                aria-controls="demo-evidence"
                onClick={() => setShowEvidence((value) => !value)}
              >
                {showEvidence ? 'Hide' : 'Inspect'} synthetic evidence
              </button>
              {showEvidence && (
                <div id="demo-evidence" className={styles.evidence}>
                  <h3>Fixture acceptance bundle</h3>
                  <pre>{'[E1, E1] → 100\n[E1, E2] → 200\n[]       → 0'}</pre>
                  <p>
                    Example expectations only. No live test results, digests, leases or usage
                    metrics.
                  </p>
                </div>
              )}
            </section>
            <aside className={styles.card} aria-label="Demo checkpoint">
              <p className={styles.eyebrow}>Governance inspector</p>
              <div role="status" aria-live="polite">
                <h2>{run.cancelled ? 'Demo cancelled' : stages[run.stage]}</h2>
                <p>
                  {run.cancelled
                    ? 'This simulated run is closed. Reset to start again.'
                    : details[run.stage][0]}
                </p>
              </div>
              {!run.cancelled && <p>{details[run.stage][1]}</p>}
              {!terminal && (
                <>
                  {(run.stage === 0 || run.stage === 1 || run.stage === 5) && (
                    <label className={styles.confirmation}>
                      <input
                        type="checkbox"
                        checked={confirmed}
                        onChange={(event) => setConfirmed(event.target.checked)}
                      />
                      I reviewed this simulated checkpoint
                    </label>
                  )}
                  <button
                    className={styles.primary}
                    disabled={(run.stage === 0 || run.stage === 1 || run.stage === 5) && !confirmed}
                    onClick={() => {
                      dispatch({ type: 'advance' })
                      setConfirmed(false)
                    }}
                  >
                    {actions[run.stage]}
                  </button>
                  <button className={styles.secondary} onClick={() => dispatch({ type: 'cancel' })}>
                    Cancel demo run
                  </button>
                </>
              )}
              {run.stage === 6 && !run.cancelled && (
                <div className={styles.evidence}>
                  <h3>Draft PR · simulated</h3>
                  <p>{run.title}</p>
                  <code>demo/credit-fix → main</code>
                  <p>No GitHub URL exists. Automatic merge is unavailable.</p>
                </div>
              )}
              <h3 className={styles.activityTitle}>Local activity</h3>
              <ol className={styles.activity}>
                {run.events.map((event, index) => (
                  <li key={index}>{event}</li>
                ))}
              </ol>
            </aside>
          </div>
        </>
      )}
    </div>
  )
}

import styles from '../components/Workspace.module.css'

const lessons = [
  ['Components & JSX', 'Start at src/main.tsx, then follow App → AppShell → the selected page.'],
  [
    'Props & lists',
    'Read PipelineStep: one typed step becomes one card; the parent owns the list.',
  ],
  [
    'Local state',
    'Open GovernanceInspector: useState only toggles an explanation, never a run state.',
  ],
  [
    'Routing & queries',
    'Trace a URL parameter into usePreviewRun and the explicitly synthetic query key.',
  ],
  [
    'Real API integration',
    'Next slice: authenticated reads and failure states. Approvals remain Go decisions.',
  ],
]
export function LearnPage() {
  return (
    <section className={styles.documentPage}>
      <p className={styles.eyebrow}>Learn through the code</p>
      <h1>
        One concept,
        <br />
        one working example.
      </h1>
      <p>
        Read the Vietnamese learning guide at <code>docs/web/react-learning.vi.md</code> alongside
        this small application.
      </p>
      <ol className={styles.lessonList}>
        {lessons.map(([title, description]) => (
          <li key={title}>
            <h2>{title}</h2>
            <p>{description}</p>
          </li>
        ))}
      </ol>
      <p className={styles.previewNote}>
        Start with a visual change or a new typed prop. Leave backend state, frozen tests and
        authorization unchanged.
      </p>
    </section>
  )
}

import { StatusBadge, type Tone } from '../../components/StatusBadge'
import { useExecutionProfile, useSourceStatus } from '../session/projectQueries'
import type { Project } from './api'
import styles from './SetupChecklist.module.css'
import ui from '../../components/ui.module.css'

type Step = { title: string; section: string; tone: Tone; label: string }
type Props = { project: Project; publishApp: boolean; onOpen: (section: string) => void }

// Reports only what the API confirmed. A failed read is "Unavailable", not "To do".
export function SetupChecklist({ project, publishApp, onOpen }: Props) {
  const ready = Boolean(project.enabled && project.repository_id && !project.archived_at)
  const sources = useSourceStatus(ready ? project.id : undefined)
  const profile = useExecutionProfile(ready ? project.id : undefined)

  function check(
    query: { isError: boolean; isPending: boolean },
    done: boolean | undefined,
  ): Pick<Step, 'tone' | 'label'> {
    if (!ready) return { tone: 'neutral', label: 'Needs a repository' }
    if (query.isError) return { tone: 'danger', label: 'Unavailable' }
    if (query.isPending) return { tone: 'neutral', label: 'Checking' }
    return done ? { tone: 'success', label: 'Ready' } : { tone: 'attention', label: 'To do' }
  }

  const steps: Step[] = [
    {
      title: 'Repository read access',
      section: 'connections',
      ...(project.repository_id
        ? { tone: 'success', label: 'Ready' }
        : { tone: 'attention', label: 'To do' }),
    },
    {
      title: 'Task source',
      section: 'connections',
      ...check(
        sources,
        sources.data?.connections.some((row) => row.available),
      ),
    },
    {
      title: 'Execution profile',
      section: 'policies',
      ...check(profile, profile.data?.configured),
    },
    {
      title: 'Draft PR publish grant',
      section: 'connections',
      ...(!publishApp
        ? { tone: 'neutral', label: 'App not configured' }
        : check({ isError: false, isPending: false }, project.publish_grant_configured)),
    },
  ]

  return (
    <section className={ui.card} aria-labelledby="setup-checklist">
      <h2 id="setup-checklist">Setup checklist</h2>
      <ul className={styles.steps}>
        {steps.map((step) => (
          <li key={step.title}>
            <button className={ui.link} onClick={() => onOpen(step.section)}>
              {step.title}
            </button>
            <StatusBadge tone={step.tone} label={step.label} />
          </li>
        ))}
      </ul>
    </section>
  )
}

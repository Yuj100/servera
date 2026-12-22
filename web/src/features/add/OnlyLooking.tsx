/** What a viewer reads wherever things are added. */
export const OnlyLooking = ({ project }: { project?: boolean }) => (
  <p className="px-6 py-10 text-center text-lead text-balance text-fg-muted">{project ? 'You can look at this project, but not add to it' : 'You can look at this workspace, but not add to it'}</p>
)

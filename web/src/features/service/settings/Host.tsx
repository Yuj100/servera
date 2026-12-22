/** A name of the net, or of an image, which breaks between its parts where it has to break. */
export function Host({ children }: { children: string }) {
  return (
    <span className="[overflow-wrap:anywhere] whitespace-normal">
      {children.split(/(?=[.:/@])/).map((part, i) => (
        <span key={i}>
          {i > 0 && <wbr />}
          {part}
        </span>
      ))}
    </span>
  )
}

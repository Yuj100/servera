// Every address of a Servera installation, handed to its Worker (ADR 0113).
export default { fetch: (req, env) => env.DOOR.fetch(req) }

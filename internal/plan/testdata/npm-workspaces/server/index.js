const express = require('express')
const cors = require('cors')

const app = express()
app.use(cors({ origin: process.env.CLIENT_URL }))
app.get('/', (req, res) => res.send('Hello from the server'))
app.listen(process.env.PORT || 3001)

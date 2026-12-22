const express = require('express')

const app = express()
app.get('/', (req, res) => res.send(`Hello from ${process.env.SITE_NAME || 'Express'}`))
app.listen(3000, () => console.log('listening'))

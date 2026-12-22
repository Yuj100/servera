import { MongoClient } from 'mongodb'
import { MONGODB_URI, RESEND_API_KEY } from '$env/static/private'

export const client = new MongoClient(MONGODB_URI)
export const key = RESEND_API_KEY

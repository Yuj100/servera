import os

import streamlit as st
from openai import OpenAI

st.title('Numbers')
client = OpenAI(api_key=os.environ['OPENAI_API_KEY'])

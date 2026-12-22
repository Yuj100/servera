from django.contrib.auth.models import User
from django.http import HttpResponse
from django.urls import path


def index(request):
    return HttpResponse(f"Hello from Django, {User.objects.count()} readers")


urlpatterns = [path("", index)]

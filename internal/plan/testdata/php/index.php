<?php
$db = new PDO('mysql:host=' . getenv('DB_HOST') . ';dbname=' . getenv('DB_NAME'), getenv('DB_USER'), getenv('DB_PASSWORD'));
echo 'Hello from PHP with ' . $db->query("select 'MySQL'")->fetchColumn();

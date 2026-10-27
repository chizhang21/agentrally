#!/usr/bin/env python3
"""Fetch the pinned Swagger UI distribution used by the offline API documentation."""
import base64
import hashlib
import io
from pathlib import Path
import tarfile
from urllib.request import urlopen

VERSION = '5.33.1'
INTEGRITY = 'H872wWkA53bFIsGgi7OWgmq+CRWw3nFQGdJWRqOB9wNwTm6e5ol34+qPDkV4AJlK+gglM2EsJiOOzsGsEGbluA=='
URL = f'https://registry.npmjs.org/swagger-ui-dist/-/swagger-ui-dist-{VERSION}.tgz'


def main():
    data = urlopen(URL, timeout=60).read()
    if base64.b64encode(hashlib.sha512(data).digest()).decode() != INTEGRITY:
        raise SystemExit('Swagger UI archive integrity mismatch')
    target = Path(__file__).resolve().parents[1] / 'orchestrator/internal/httpapi/documentation'
    target.mkdir(parents=True, exist_ok=True)
    with tarfile.open(fileobj=io.BytesIO(data)) as archive:
        for name in ['swagger-ui-bundle.js', 'swagger-ui.css', 'LICENSE']:
            member = archive.getmember('package/' + name)
            if not member.isfile():
                raise SystemExit(f'Unexpected Swagger UI archive member: {name}')
            target.joinpath(name).write_bytes(archive.extractfile(member).read())
    print(f'Installed Swagger UI {VERSION}; npm archive SHA512 verified')


if __name__ == '__main__':
    main()

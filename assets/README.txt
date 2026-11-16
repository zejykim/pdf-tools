PdfTools 아이콘 폴더 (assets)
===========================

이 폴더에 PNG 이미지 파일(예: appicon.png, icon.png 등, 256x256 이상 정사각형 권장)을
넣어두고 프로젝트 루트에서 .\build.ps1을 실행하면 빌드 시 자동으로 아래 항목에 적용됩니다:

1. dist\PdfTools.exe (윈도우 탐색기 실행 파일 아이콘 + 창 제목표시줄/작업표시줄 아이콘)
2. installer\Output\PdfToolsSetup-1.0.0.exe (설치 프로그램 아이콘)

참고:
- assets 폴더에 .png 파일이 여러 개 있으면 appicon.png -> icon.png -> 알파벳 첫 번째 파일 순으로 사용됩니다.
- .png 파일이 없으면 기존 리소스 파일을 정리하고 기본 아이콘으로 빌드합니다.

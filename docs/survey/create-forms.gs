/**
 * 先生呼び出し 試用アンケート(学生用・先生用)の Google フォームを作るスクリプト
 *
 * 使い方
 * 1. https://script.google.com を開き「新しいプロジェクト」
 * 2. このファイルの中身をすべて貼り付けて保存
 * 3. 上の関数の選択で createSurveys を選び「実行」(初回は権限の許可を求められるので許可する)
 * 4. 「実行ログ」に出る 2 つの「回答用 URL」を .env の SURVEY_URL_STUDENT / SURVEY_URL_TEACHER に書く
 *
 * フォームと回答のスプレッドシートは自分の Google ドライブにできます。質問はあとからフォームの画面で自由に直せます。
 * 回答は匿名(メールアドレスを集めない)です。
 */
function createSurveys() {
  var student = createStudentSurvey();
  var teacher = createTeacherSurvey();
  Logger.log('学生用 回答用 URL: ' + student.getPublishedUrl());
  Logger.log('学生用 編集 URL : ' + student.getEditUrl());
  Logger.log('先生用 回答用 URL: ' + teacher.getPublishedUrl());
  Logger.log('先生用 編集 URL : ' + teacher.getEditUrl());
}

var DEVICES = ['iPhone', 'iPad', 'Android スマホ・タブレット', 'パソコン', 'その他'];

function setupForm(title, description) {
  var form = FormApp.create(title);
  form.setDescription(description);
  form.setCollectEmail(false);
  form.setAllowResponseEdits(false);
  form.setLimitOneResponsePerUser(false); // Google にログインしていなくても答えられるように
  try {
    form.setRequireLogin(false); // 学校の Google Workspace で作ったときも、学外アカウント(Microsoft ログインの学生)が答えられるように
  } catch (e) {
    // 個人の Google アカウントではこの設定がない(もともとログイン不要)
  }
  form.setProgressBar(true);
  form.setConfirmationMessage('ご協力ありがとうございました。いただいた意見は改善に使わせていただきます。');
  var sheet = SpreadsheetApp.create(title + '(回答)');
  form.setDestination(FormApp.DestinationType.SPREADSHEET, sheet.getId());
  return form;
}

function scale(form, title, low, high, required) {
  form.addScaleItem().setTitle(title).setBounds(1, 5).setLabels(low, high).setRequired(required !== false);
}

function createStudentSurvey() {
  var form = setupForm(
    '先生呼び出し 試用アンケート(学生用)',
    '授業中に先生を呼び出すアプリを試しに使ってもらいました。使ってみた感想を教えてください(3分ほど・匿名)。'
  );

  form.addSectionHeaderItem().setTitle('使った環境');
  form.addMultipleChoiceItem().setTitle('おもに使った端末').setChoiceValues(DEVICES).setRequired(true);
  form.addMultipleChoiceItem().setTitle('ホーム画面への追加(アプリとして入れること)はできましたか')
    .setChoiceValues(['すぐにできた', '手間取ったができた', 'できなかった', '覚えていない']).setRequired(true);
  form.addParagraphTextItem().setTitle('ホーム画面への追加で困ったことがあれば教えてください');

  form.addPageBreakItem().setTitle('使った機能');
  form.addCheckboxItem().setTitle('使った機能をすべて選んでください').setChoiceValues([
    '質問で呼び出す',
    '課題チェックで呼び出す',
    '呼び出しを取り消す',
    '自分の順番・待っている人数を見る',
    'トイレの知らせ',
    '授業から抜ける(間違えて参加したとき)',
    'どれも使わなかった'
  ]).setRequired(true);
  form.addMultipleChoiceItem().setTitle('授業中、呼び出しは何回くらい使いましたか(1回の授業あたり)')
    .setChoiceValues(['0回', '1回', '2〜3回', '4回以上']).setRequired(true);

  form.addPageBreakItem().setTitle('使ってみて');
  scale(form, 'アプリは使いやすかったですか', '使いにくい', '使いやすい');
  scale(form, '手を挙げるよりも、先生を呼びやすかったですか', '呼びにくい', '呼びやすい');
  scale(form, '順番が分かることで、待つあいだ安心できましたか', '安心できない', '安心できた');
  scale(form, 'QR コードで授業に参加するのは簡単でしたか', '難しい', '簡単');
  form.addParagraphTextItem().setTitle('困ったこと・分かりにくかったところ');
  form.addParagraphTextItem().setTitle('あったらいいと思う機能');

  form.addPageBreakItem().setTitle('これから');
  scale(form, 'ほかの授業でもこのアプリを使いたいですか', '使いたくない', '使いたい');
  form.addParagraphTextItem().setTitle('そのほか、自由にどうぞ');
  return form;
}

function createTeacherSurvey() {
  var form = setupForm(
    '先生呼び出し 試用アンケート(先生用)',
    '授業中の呼び出しアプリを試用いただきありがとうございました。本導入に向けて、ご意見をお聞かせください(5分ほど・匿名)。'
  );

  form.addSectionHeaderItem().setTitle('使った環境');
  form.addCheckboxItem().setTitle('使った端末(すべて)').setChoiceValues(DEVICES).setRequired(true);
  form.addMultipleChoiceItem().setTitle('試用した授業の人数(だいたい)')
    .setChoiceValues(['〜20人', '21〜40人', '41〜80人', '81人以上']).setRequired(true);
  form.addMultipleChoiceItem().setTitle('試用した授業の回数')
    .setChoiceValues(['1回', '2〜3回', '4回以上']).setRequired(true);

  form.addPageBreakItem().setTitle('使った機能');
  form.addCheckboxItem().setTitle('使った機能をすべて選んでください').setChoiceValues([
    'ルームの作成・時間割の設定',
    'QR コードを見せて学生を参加させる',
    '呼び出しの通知を受け取る',
    '呼び出しに対応する(対応済み・メモ)',
    'メモの閲覧・CSV 保存',
    'ほかの先生を招待する',
    'トイレに行っている学生の確認・解除',
    '使い方のページ'
  ]).setRequired(true);
  form.addMultipleChoiceItem().setTitle('呼び出しの通知は届きましたか')
    .setChoiceValues(['毎回届いた', 'だいたい届いた', '届かないことが多かった', '通知をオンにしていない']).setRequired(true);
  form.addMultipleChoiceItem().setTitle('通知の回数・タイミングはどうでしたか')
    .setChoiceValues(['ちょうどよい', '多すぎる・うるさい', '少ない・気づかないことがあった']).setRequired(true);

  form.addPageBreakItem().setTitle('授業への効果');
  scale(form, 'アプリは使いやすかったですか', '使いにくい', '使いやすい');
  scale(form, '誰から対応すればよいか分かりやすくなりましたか', '変わらない', '分かりやすくなった');
  scale(form, '手を挙げる方式と比べて、質問・課題チェックの数は増えたと感じますか', '減った', '増えた');
  scale(form, '授業の進行は楽になりましたか', '大変になった', '楽になった');
  form.addMultipleChoiceItem().setTitle('学生に「ホーム画面への追加」を必須にしたことで問題はありましたか')
    .setChoiceValues(['特に問題なかった', '追加に時間がかかる学生がいた', '追加できない学生がいた', '分からない']).setRequired(true);
  form.addParagraphTextItem().setTitle('困ったこと・分かりにくかったところ');
  form.addParagraphTextItem().setTitle('追加・改善してほしい機能');

  form.addPageBreakItem().setTitle('これから');
  scale(form, '今後の授業でも使いたいですか', '使いたくない', '使いたい');
  form.addMultipleChoiceItem().setTitle('ほかの先生にすすめたいですか')
    .setChoiceValues(['すすめたい', 'どちらとも言えない', 'すすめない']).setRequired(true);
  form.addParagraphTextItem().setTitle('そのほか、自由にどうぞ');
  return form;
}

import { Component, inject, provideZonelessChangeDetection, signal } from '@angular/core';
import { HttpClient, HttpErrorResponse, HttpHeaders, provideHttpClient } from '@angular/common/http';
import { FormsModule } from '@angular/forms';
import { bootstrapApplication } from '@angular/platform-browser';
import { firstValueFrom } from 'rxjs';

type Direction = 'en-ru' | 'ru-en';
type Question = { id: number; prompt: string; revision: number; dictionary: boolean };
type Result = { correct: boolean; expected: string; due: string };

@Component({
  selector: 'flipcards-root',
  imports: [FormsModule],
  templateUrl: './study.html',
})
class FlipCards {
  private readonly http = inject(HttpClient);
  readonly token = signal(sessionStorage.getItem('flipcards-token') ?? '');
  readonly direction = signal<Direction>('en-ru');
  readonly question = signal<Question | null>(null);
  readonly result = signal<Result | null>(null);
  readonly busy = signal(false);
  readonly ready = signal(false);
  readonly error = signal('');
  readonly notice = signal('');
  key = '';
  answer = '';
  english = '';
  russian = '';

  constructor() {
    if (this.token()) void this.next();
  }

  login() {
    const key = this.key.trim();
    if (!key) return;
    this.token.set(key);
    sessionStorage.setItem('flipcards-token', key);
    this.key = '';
    void this.next();
  }

  logout() {
    sessionStorage.removeItem('flipcards-token');
    this.token.set('');
    this.question.set(null);
    this.result.set(null);
    this.ready.set(false);
    this.error.set('');
    this.notice.set('');
    this.answer = '';
  }

  next(direction = this.direction()) {
    return this.run(async () => {
      this.direction.set(direction);
      this.result.set(null);
      this.question.set(null);
      this.ready.set(false);
      this.answer = '';
      await this.fetchNext();
    });
  }

  check(answer: string) {
    const q = this.question();
    if (!q || this.result()) return;
    return this.run(async () => {
      this.result.set(await firstValueFrom(this.http.post<Result>(
        '/api/reviews/' + q.id,
        { direction: this.direction(), revision: q.revision, answer },
        this.options(),
      )));
    });
  }

  add() {
    return this.run(async () => {
      await firstValueFrom(this.http.post('/api/cards', {
        english: this.english,
        russian: this.russian,
      }, this.options()));
      this.english = '';
      this.russian = '';
      this.notice.set('Карточка в колоде');
      if (!this.question()) await this.fetchNext();
    });
  }

  private async fetchNext() {
    this.question.set(await firstValueFrom(this.http.get<Question | null>(
      '/api/reviews/next',
      { ...this.options(), params: { direction: this.direction() } },
    )));
    this.ready.set(true);
  }

  private options() {
    return { headers: new HttpHeaders({ Authorization: 'Bearer ' + this.token() }) };
  }

  private async run(task: () => Promise<void>) {
    if (this.busy()) return;
    this.busy.set(true);
    this.error.set('');
    this.notice.set('');
    try {
      await task();
    } catch (error) {
      const status = error instanceof HttpErrorResponse ? error.status : 0;
      if (status === 401) this.logout();
      this.error.set(
        status === 401 ? 'Ключ доступа не принят.' :
        status === 409 ? 'Карточка уже проверена. Обновите очередь.' :
        status === 400 ? 'Проверьте текст карточки.' :
        'Запрос не выполнен. Попробуйте ещё раз.',
      );
    } finally {
      this.busy.set(false);
    }
  }
}

bootstrapApplication(FlipCards, {
  providers: [provideZonelessChangeDetection(), provideHttpClient()],
}).catch(console.error);
